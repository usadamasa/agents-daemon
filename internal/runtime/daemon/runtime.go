// Package daemon は agents-daemon の監視デーモンの実体 (ポーリングループ、
// 起動の排他 (lock) と PID ファイル、status snapshot、dry-run 経路) を提供する。daemoncli の
// daemon / status / stop はこのパッケージを薄く呼び出すだけの cobra 配線に徹する。
package daemon

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/usadamasa/agents-daemon/internal/applog"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/claudesessions"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend"
	"github.com/usadamasa/agents-daemon/internal/runtime/config"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon/reaper"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon/refpoll"
	"github.com/usadamasa/agents-daemon/internal/sessionstate"
	"github.com/usadamasa/agents-daemon/internal/spawnedsession"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// maxConsecutiveTickFailures は PaneList の取得にこの回数だけ連続で
// 失敗したら daemon が自己終了する閾値。多重化ツールの server が落ちたまま無限に回り続けて
// ログを埋め尽くすのを防ぐ。
const maxConsecutiveTickFailures = 10

// paneEntry は daemon が pane 1 枚ぶんに保持する、ログの重複を抑えるための状態。
type paneEntry struct {
	// loggedUnknownReason は最後にログへ書いた Pane.UnknownReason。同じ理由が続く間は書かない。
	loggedUnknownReason string
	// loggedLocationReason は最後にログへ書いた Pane.LocationReason。同じ理由が続く間は書かない。
	loggedLocationReason string
}

// multiplexerClient は daemon が多重化ツールに対して使う操作。tick の pane の列挙と、起動時の到達性だけで、pane を
// 読まず送らない (#301)。backend.Connect が返す multiplexer.Client (全部入り) をそのまま渡す。購読
// (multiplexer.Watcher) と起こした session の後片付け (reaper.Client) は持つ実装だけが満たす別の口で、型で確かめる。
type multiplexerClient interface {
	// PaneList は現在の全 pane を返す。
	PaneList(ctx context.Context) ([]multiplexer.Pane, error)
	// Reachable は多重化ツールの server に到達できるかを確認する。起動時に 1 回だけ呼ぶ。
	Reachable(ctx context.Context) error
}

// daemonRuntime は 1 回の --foreground 実行に閉じたループの可変状態をまとめる。
// pane ごとの状態は PaneID (rex の block ID) をキーにする。
type daemonRuntime struct {
	client multiplexerClient
	// backend は client の多重化ツールの種類。status.json に書くだけで判定には使わない。
	backend string
	log     *applog.Logger
	// fs は attachStateDir と attachClaudeConfigDir が組むストアと、housekeeping が消すログの FS。
	// newDaemonRuntime は OS の FS を置き、テストはメモリ上の FS に差し替えてから attach する。
	fs statefs.FS
	// repoKey は attachStateDir が辺と台帳に置く repo の鍵の求め方。nil ならストアの既定 (git で求める)。
	repoKey func(cwd string) string
	// statusPath と store はプロセスの生存期間で固定なのでここに置く。
	statusPath string
	store      sessionstate.Store
	// tasks は hook が書くタスクの記録 (tasklog)。daemon は housekeeping で消すだけ。
	// ゼロ値は何も消さない。
	tasks tasklog.Store
	// works は hook が書くセッションの作業の記録 (worklog)。daemon は tick で生きているセッションの mtime を進め、
	// housekeeping で消す。ゼロ値は何もしない。
	works worklog.Store
	// edges は `edge add` が書くセッションをまたぐ辺 (edge)。daemon は tick ごとに session:<名前> の
	// 端点を台帳のセッションに結びつけ、housekeeping で消す。ゼロ値は何もしない。
	edges edge.Store
	// sessions はセッション台帳 (ledger)。daemon だけが tick ごとに書き、housekeeping で消す。
	// ゼロ値は書かない。
	sessions ledger.Store
	// claudeSessions は Claude Code のセッションの登録簿 (claudesessions)。台帳に書く名前 (ListAgents の名前) と、
	// statusline の記録から session の引けない pane の session_id (前景の pid から) をここから引く。ゼロ値はどちらも引かない。
	claudeSessions claudesessions.Store
	// parking は `park add` が書くパーキングのメモ (parking)。daemon は housekeeping で消すだけ。
	// ゼロ値は何も消さない。
	parking parking.Store
	// eventLog は CLI と mod が書く出来事のログ (eventlog)。daemon は housekeeping で rotate 済みの
	// ものを消すだけ。ゼロ値は何も消さない。
	eventLog string
	// refs は辺の端点の issue / PR の状態の写し (refstate)。refPoll が tick ごとに引いて書き、housekeeping で消す。
	// ゼロ値 (refPoll が nil) は引かない。
	refs    refstate.Store
	refPoll *refpoll.Poller
	// spawned は spawn と peer-sessions skill が起こした session の印 (spawnedsession)。reaper が tick ごとに回り、
	// housekeeping で消す。reaper が nil (多重化ツールが後片付けの操作を持たない) なら回らない。
	spawned             spawnedsession.Store
	reaper              *reaper.Reaper
	startedAt           time.Time
	panes               map[string]*paneEntry
	consecutiveFailures int
	idleSince           time.Time // ゼロ値は「非アイドル (Claude pane が存在する)」
	lastHousekeepAt     time.Time // ゼロ値は「まだ 1 度も掃除していない」
	// listed は最後の tick が pane を一覧できたか。一覧できた tick は生きているセッションの記録の mtime を進めるので、
	// housekeeping はこれが真のときだけ消す。起動から最初の tick までと、一覧に失敗した tick の後は消さない
	// (長く止まった後の起動で、mtime を進める前に生きているセッションの記録を消さないため。models/card の CardRestart)。
	listed bool
	// liveSessions は最後の tick で pane が見えたセッション。housekeeping が終了したセッションを見分けるのに使う。
	liveSessions []string
	// livePlaces は最後の tick で pane が見えたセッションとその cwd。refPoll が PR を出したセッションを引くのに使う。
	livePlaces []refpoll.Session
}

// workSessions は refPoll が PR を出したセッションを引く元 (作業の記録と、最後の tick で見えたセッション)。
func (r *daemonRuntime) workSessions() refpoll.WorkSessions {
	return refpoll.WorkSessions{Works: r.works, Places: func() []refpoll.Session { return r.livePlaces }, Log: r.log}
}

func newDaemonRuntime(client multiplexerClient, log *applog.Logger, statusPath string, store sessionstate.Store, startedAt time.Time) *daemonRuntime {
	return &daemonRuntime{
		client:     client,
		fs:         statefs.OS(),
		store:      store,
		log:        log,
		statusPath: statusPath,
		startedAt:  startedAt,
		panes:      map[string]*paneEntry{},
	}
}

// tick は 1 回分のポーリングを処理する。設定を毎回読み直すことで、daemon を
// 再起動せずに設定変更を反映できる (参考実装からの踏襲)。
// 返り値の cfg は呼び出し元がポーリング間隔の更新に使う。shutdown=true は
// 呼び出し元がループを終了すべきことを表す。
func (r *daemonRuntime) tick(ctx context.Context, cfgPath string, now time.Time) (shutdown bool, cfg config.Config, err error) {
	cfg, cfgErr := config.LoadFS(r.fs, cfgPath)
	if cfgErr != nil {
		r.log.Logf("設定の読み込みでエラー、デフォルト値で継続します: %v", cfgErr)
	}

	panes, err := r.client.PaneList(ctx)
	r.listed = err == nil
	if err != nil {
		r.consecutiveFailures++
		if r.consecutiveFailures >= maxConsecutiveTickFailures {
			r.log.Logf("pane list の取得に %d 回連続で失敗したため daemon を終了します: %v", r.consecutiveFailures, err)
			return true, cfg, err
		}
		return false, cfg, fmt.Errorf("pane list の取得に失敗 (%d 回連続): %w", r.consecutiveFailures, err)
	}
	r.consecutiveFailures = 0
	r.resolveSessionIDs(panes)

	seen := make(map[string]bool, len(panes))
	statusPanes := make([]daemonstate.PaneStatus, 0, len(panes))
	for _, pane := range panes {
		if !multiplexer.IsClaudeAgent(pane) {
			continue
		}
		seen[pane.PaneID] = true
		r.logPaneReasons(pane)
		statusPanes = append(statusPanes, paneStatus(pane, now))
	}
	r.forgetUnseen(seen)

	if err := daemonstate.WriteStatusSnapshot(r.fs, r.statusPath, os.Getpid(), r.backend, r.startedAt, now, statusPanes); err != nil {
		r.log.Logf("status snapshot の書き込みに失敗: %v", err)
	}
	r.observeSessions(statusPanes, now)
	r.refPoll.Refresh(ctx, now)
	r.reaper.Reap(ctx, now)

	if len(statusPanes) == 0 {
		if r.idleSince.IsZero() {
			r.idleSince = now
		} else if now.Sub(r.idleSince) >= time.Duration(cfg.IdleShutdownMinutes)*time.Minute {
			r.log.Logf("Claude pane が %d 分間 0 件のため daemon を終了します", cfg.IdleShutdownMinutes)
			return true, cfg, nil
		}
	} else {
		r.idleSince = time.Time{}
	}

	return false, cfg, nil
}

// resolveSessionIDs は statusline の記録 (context/) から session の引けなかった Claude の pane の SessionID を、
// 前景の pid で Claude Code の登録簿から補う。statusline を配線していないセッションも台帳と依存図に載せられるようにする。
func (r *daemonRuntime) resolveSessionIDs(panes []multiplexer.Pane) {
	if err := r.claudeSessions.Fill(panes); err != nil {
		r.log.Logf("Claude Code の登録簿の読み込みに失敗、pid から session_id を補いません: %v", err)
	}
}

// logPaneReasons は pane を読み切れなかった理由を、pane ごとに理由が変わったときだけログに残す。
func (r *daemonRuntime) logPaneReasons(pane multiplexer.Pane) {
	entry, ok := r.panes[pane.PaneID]
	if !ok {
		entry = &paneEntry{}
		r.panes[pane.PaneID] = entry
	}
	r.logUnknownReason(pane, entry)
	r.logLocationReason(pane, entry)
}

// logUnknownReason は record があるのに使えず unknown になった理由を、理由が変わったときだけログに残す。
// 理由が無いと「静かに止まった」ように見える。
func (r *daemonRuntime) logUnknownReason(pane multiplexer.Pane, entry *paneEntry) {
	if pane.UnknownReason == entry.loggedUnknownReason {
		return
	}
	entry.loggedUnknownReason = pane.UnknownReason
	if pane.UnknownReason != "" {
		r.log.Logf("pane %s: agent_status を判定できません: %s", pane.PaneID, pane.UnknownReason)
	}
}

// logLocationReason は置き場 (rex の session と window) を読めなかった理由を、理由が変わったときだけログに残す。
// 残さないと、依存図で置き場が無いのが rex の変更で壊れたからか、置き場が本当に空なのかを見分けられない。
func (r *daemonRuntime) logLocationReason(pane multiplexer.Pane, entry *paneEntry) {
	if pane.LocationReason == entry.loggedLocationReason {
		return
	}
	entry.loggedLocationReason = pane.LocationReason
	if pane.LocationReason != "" {
		r.log.Logf("pane %s: rex の置き場を読めません: %s", pane.PaneID, pane.LocationReason)
	}
}

// forgetUnseen は消えた pane のエントリを捨てる。
// 捨てずに放置すると pane の入れ替わりのたびに無限に育ってしまう。
func (r *daemonRuntime) forgetUnseen(seen map[string]bool) {
	for paneID := range r.panes {
		if !seen[paneID] {
			delete(r.panes, paneID)
		}
	}
}

// paneStatus は status.json に書く pane 1 枚ぶんのスナップショットを組む。
func paneStatus(pane multiplexer.Pane, now time.Time) daemonstate.PaneStatus {
	st := daemonstate.PaneStatus{
		PaneID:       pane.PaneID,
		SessionID:    pane.SessionID,
		CWD:          pane.CWD,
		AgentStatus:  string(pane.AgentStatus),
		AgentKind:    pane.AgentKind,
		AgentMessage: pane.AgentMessage,
		LastTickAt:   now,
	}
	if loc := pane.Location; loc.SessionID != "" {
		st.Rex = &protocol.RexPlacement{SessionID: loc.SessionID, SessionLabel: loc.SessionLabel, WindowID: loc.WindowID, WindowLabel: loc.WindowLabel}
	}
	return st
}

// watchStopWait は購読を止めてから後始末 (購読の接続を close frame で閉じ終える) を待つ上限。
const watchStopWait = 2 * time.Second

// startWatch は client が多重化ツールの出来事を購読できれば始める。tick の pane の一覧が多重化ツールを叩かずに取れる
// ようになり、購読できない間は tick が全列挙する。返す stop は購読を止めて後始末を待つ。daemon は終わる前に呼び、
// 入れ替わりのたびに購読の client が多重化ツールに残らないようにする。
func startWatch(ctx context.Context, client multiplexerClient, log *applog.Logger) (stop func()) {
	w, ok := client.(multiplexer.Watcher)
	if !ok {
		return func() {}
	}
	watchCtx, cancel := context.WithCancel(ctx)
	done := w.Watch(watchCtx, log.Logf)
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(watchStopWait):
			log.Logf("購読の後始末が %s で終わりませんでした", watchStopWait)
		}
	}
}

// reachTimeout は起動時に多重化ツールの server への到達を待つ上限。
const reachTimeout = 10 * time.Second

// connect は多重化ツールに繋ぎ、server に到達できることを確かめてから、daemon が使う形 (multiplexerClient) で返す。
// 到達できなければ起動しない。
func connect(ctx context.Context, store sessionstate.Store) (kind string, client multiplexerClient, err error) {
	kind, execClient, err := backend.Connect(os.Getenv, store.Context)
	if err != nil {
		return "", nil, err
	}
	reachCtx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	if err := execClient.Reachable(reachCtx); err != nil {
		backend.Close(execClient)
		return "", nil, fmt.Errorf("%s に到達できないため起動しません: %w", kind, err)
	}
	return kind, execClient, nil
}

// assembleRuntime は daemon のループが回す runtime を組み立て、state の置き場と Claude Code の設定ディレクトリを
// 配線する。dry-run なら、起こした session を reaper が閉じない。
func assembleRuntime(client multiplexerClient, kind string, p apppath.Paths, store sessionstate.Store, log *applog.Logger, dryRun bool, now time.Time) *daemonRuntime {
	if dryRun {
		log.Logf("dry-run モード: pane の列挙と記録は通常どおり行うが、起こした session の後片付けはしない")
	}
	runtime := newDaemonRuntime(client, log, p.StatusFile(), store, now)
	runtime.backend = kind
	runtime.attachStateDir(p.StateDir())
	ws := runtime.workSessions()
	runtime.refPoll = refpoll.New(runtime.edges, runtime.refs, refpoll.GH, ws.Live, ws.Issuers, log)
	runtime.refPoll.Mentions(runtime.tasks.List, runtime.works.List, refpoll.GHKind)
	if c, ok := client.(reaper.Client); ok {
		runtime.reaper = reaper.New(runtime.spawned, c, log, dryRun)
	}
	if claudeConfig, err := apppath.ClaudeConfigDir(); err != nil {
		log.Logf("Claude Code の設定ディレクトリを決められないため、pid から session_id を補わず、台帳にセッション名も書きません: %v", err)
	} else {
		runtime.attachClaudeConfigDir(claudeConfig)
	}
	return runtime
}

// RunForeground は --foreground の本体。SessionStart から detach 起動された
// 子プロセスも最終的にここへ辿り着く。
func RunForeground(ctx context.Context, p apppath.Paths, dryRun bool) error {
	// lock は設定や rex を見る前に取る。後に回すと、その間に起きた別の process と 2 つ進む。起こした親 (--ensure、
	// 入れ替わり) が継がせた lock があればそれを持つ。
	// 以降のどこで戻っても、process の終了で OS が lock を解放する。
	lock, err := daemonstate.AcquireOrInheritLock(daemonstate.LockFile(p))
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()

	cfg, err := config.Load(p.ConfigFile())
	if err != nil {
		return fmt.Errorf("設定の読み込みに失敗: %w", err)
	}
	if !cfg.Enabled {
		return fmt.Errorf("%s の enabled が false のため起動しません", p.ConfigFile())
	}

	store := sessionstate.New(p.StateDir())
	kind, client, err := connect(ctx, store)
	if err != nil {
		return err
	}
	defer backend.Close(client)

	if err := daemonstate.WritePIDFile(statefs.OS(), p.PIDFile(), os.Getpid()); err != nil {
		return err
	}

	log := applog.NewLogger(p.LogFile(), time.Now)
	defer func() { _ = log.Close() }()
	log.Logf("daemon 起動 (pid %d, backend=%s, pollIntervalSeconds=%d)", os.Getpid(), kind, cfg.PollIntervalSeconds)

	now := time.Now()
	runtime := assembleRuntime(client, kind, p, store, log, dryRun, now)

	// 実行ファイルの差し替えに気づくための基準。取得できなければ更新検知だけを
	// 諦める (path が空の stamp は changed() が常に false を返す)。
	stamp, stampErr := currentBinaryStamp()
	if stampErr != nil {
		log.Logf("実行ファイルの情報を取得できないため、更新の自動反映を無効にします: %v", stampErr)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)

	loopCtx, stop := context.WithCancel(ctx)
	defer stop()

	defer startWatch(loopCtx, runtime.client, log)()

	cleanup := func(reason string) {
		if err := daemonstate.RemoveOwnPIDFile(statefs.OS(), p.PIDFile(), os.Getpid()); err != nil {
			log.Logf("PID ファイルの削除に失敗: %v", err)
		}
		log.Logf("daemon 終了 (pid %d): %s", os.Getpid(), reason)
	}

	pollInterval := time.Duration(cfg.PollIntervalSeconds) * time.Second

	for {
		select {
		case sig := <-sigCh:
			cleanup(fmt.Sprintf("シグナル %v を受信", sig))
			return nil
		case <-loopCtx.Done():
			cleanup("context がキャンセルされた")
			return nil
		case <-time.After(pollInterval):
			// 実行ファイルが差し替わっていたら、後始末をしてから新しい版へ
			// 入れ替わる (理由は selfupdate.go を参照)。
			if stamp.changed() {
				cleanup("実行ファイルが更新されたため入れ替わります")
				replaceSelf(log, lock, stamp, dryRun, p)
				return nil
			}

			tickNow := time.Now()
			// 掃除は前の tick が pane を一覧できたときだけ消す (housekeep)。起動後の最初の掃除は最初の tick の後になる。
			if runtime.housekeepDue(tickNow) {
				runtime.housekeep(p.LogFile(), tickNow)
			}
			shutdown, tickCfg, tickErr := runtime.tick(loopCtx, p.ConfigFile(), tickNow)
			if tickErr != nil {
				log.Logf("tick でエラー: %v", tickErr)
			}
			pollInterval = time.Duration(tickCfg.PollIntervalSeconds) * time.Second
			if shutdown {
				cleanup("自己終了条件を満たした")
				return nil
			}
		}
	}
}
