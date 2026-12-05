package daemon

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/usadamasa/agents-daemon/internal/applog"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/eventlog"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/quotaresume"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon/limitlog"
	"github.com/usadamasa/agents-daemon/internal/spawnedsession"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/turnfailure"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// ランタイム状態は揮発物として扱い、daemon 自身が古いものを消す。sidecar file の
// 保持期間は書式のパッケージ (ratelimit、sessioncontext、tasklog、parking、edge、ledger、limitlog、turnfailure、quotaresume) が持つ (どれだけ古い state が
// 判定に効くかは、その state を読む側の知識のため)。ここに残すのはログの保持期間と、掃除の間隔だけ。
const (
	// logRetention は rotate 済みログ (daemon.log.YYYY-MM-DD と events.log.YYYY-MM-DD) を残す期間。
	// ログは出来事があったときだけ伸びるので、1 週間ぶんあれば振り返りに足りる。
	logRetention = 7 * 24 * time.Hour
	// housekeepInterval は削除を試みる間隔。起動後は pane を一覧できた最初の tick の後に 1 回走る。
	housekeepInterval = time.Hour
)

// attachStateDir は housekeeping が消す対象 (tasks / work / parking / edges / sessions / events log / limit-events /
// turn-failures / quota-resume) の置き場を stateDir から配線する。sessions と limit-events は daemon が書く先、edges は
// daemon が端点を結びつける先、turn-failures は上限の出来事に添えて読む先、quota-resume は待機明けに送るキーを選ぶときに
// 読む先でもある。
func (r *daemonRuntime) attachStateDir(stateDir string) {
	r.tasks = tasklog.NewFS(r.fs, stateDir)
	r.works = worklog.NewFS(r.fs, stateDir)
	r.parking = parking.NewFS(r.fs, stateDir)
	r.edges = edge.NewFS(r.fs, stateDir)
	r.sessions = ledger.NewFS(r.fs, stateDir)
	if r.repoKey != nil {
		r.edges.RepoKey = r.repoKey
		r.sessions.RepoKey = r.repoKey
	}
	r.eventLog = eventlog.Path(stateDir)
	r.limits = limitlog.NewFS(r.fs, stateDir)
	r.turnFailures = turnfailure.NewFS(r.fs, stateDir)
	r.resumeNotices = quotaresume.NewFS(r.fs, stateDir)
	r.refs = refstate.NewFS(r.fs, stateDir)
	r.spawned = spawnedsession.NewFS(r.fs, stateDir)
}

// housekeepDue は前回の housekeeping から housekeepInterval 以上経ったかを返す。
func (r *daemonRuntime) housekeepDue(now time.Time) bool {
	return r.lastHousekeepAt.IsZero() || !now.Before(r.lastHousekeepAt.Add(housekeepInterval))
}

// sidecar は housekeeping が消す記録の 1 種類。label はログの文面、prune は消した数を返す。
type sidecar struct {
	label string
	prune func(now time.Time) (int, error)
}

// sidecars は保持期間を書式のパッケージが持つ記録の一覧。並びがそのままログの並びになる。
// 記録を足すときはここに 1 行足す (housekeep は変えない)。タスクの記録は作業の記録と辺の後に消す。作業の記録が消える回に
// 残していた完了タスクも消し、作業の記録の無いセッションに完了タスクだけが残る窓を作らない (models/card)。辺の後に消すのは、
// 同じ回に消えた辺の端点の完了タスクを残さないためでもある。
func (r *daemonRuntime) sidecars() []sidecar {
	return []sidecar{
		{"作業の記録", r.works.Prune},
		{"パーキング", r.parking.Prune},
		{"辺", r.edges.Prune},
		{"タスクの記録", r.pruneTasks},
		{"上限の出来事", r.limits.Prune},
		{"セッション台帳", r.sessions.Prune},
		{"turn の失敗", r.turnFailures.Prune},
		{"上限待ちの通知", r.resumeNotices.Prune},
		{"外部の参照", r.refs.Prune},
	}
}

// keepCompletedTasks はセッションの完了タスクを残すか。終了したセッションの分は、作業の記録が消えるまで残す。
func (r *daemonRuntime) keepCompletedTasks(sessionID string) bool {
	_, found := r.works.Get(sessionID)
	return found && !slices.Contains(r.liveSessions, sessionID)
}

// pruneTasks はタスクの記録を消す。辺は辺の掃除の後に読むので、同じ回に保持期間で消えた辺の端点の完了タスクは残さない。
// 辺を読めなければ、どのタスクも端点とみなさない。
func (r *daemonRuntime) pruneTasks(now time.Time) (int, error) {
	endpoint, err := r.edges.TaskEndpoints()
	if err != nil {
		r.log.Logf("辺の読み込みでエラー: %v", err)
	}
	return r.tasks.Prune(now, r.keepCompletedTasks, endpoint)
}

// housekeep は保持期間を過ぎた rotated ログと sidecar file を消す。何かを
// 消したときと失敗したときだけログに書く (静かな tick と同じ扱い)。
// 直前の tick が pane を一覧できていなければ (起動直後、一覧の失敗) 何もせず、次の tick の後に回す。生きている
// セッションの記録は tick が mtime を進めて初めて保持期間の内に入るため。
func (r *daemonRuntime) housekeep(logPath string, now time.Time) {
	if !r.listed {
		return
	}
	r.lastHousekeepAt = now

	logs := 0
	// 出来事のログ (events.log) も daemon.log と同じ規則で消す。
	for _, path := range []string{logPath, r.eventLog} {
		if path == "" {
			continue
		}
		n, err := applog.PruneRotated(r.fs, path, now, logRetention)
		if err != nil {
			r.log.Logf("rotated ログの削除でエラー: %v", err)
		}
		logs += n
	}
	states, contexts, err := r.store.Prune(now)
	if err != nil {
		r.log.Logf("sidecar file の削除でエラー: %v", err)
	}
	removed := logs + states + contexts
	counts := []string{
		fmt.Sprintf("rotated ログ %d 件", logs),
		fmt.Sprintf("利用上限 state %d 件", states),
		fmt.Sprintf("context state %d 件", contexts),
	}
	for _, s := range r.sidecars() {
		n, err := s.prune(now)
		if err != nil {
			r.log.Logf("%sの削除でエラー: %v", s.label, err)
		}
		removed += n
		counts = append(counts, fmt.Sprintf("%s %d 件", s.label, n))
	}
	if removed > 0 {
		r.log.Logf("保持期間を過ぎたファイルを削除しました: %s", strings.Join(counts, "、"))
	}
}
