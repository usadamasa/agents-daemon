// Package eventlog は依存図とパーキングロットの経路 (タスクの記録、パーキング、アプリからの送達、mod) で起きたことを、
// 後から読めるログに 1 行 1 件で書く (#146)。daemon のプロセスを通らない CLI と mod (`event-log` 経由) が書き、
// `agents-daemon logs --events` が読む。
//
//	logs/events.log              現行のログ
//	logs/events.log.YYYY-MM-DD   日付が変わって退避したもの (daemon の housekeeping が消す)
//
// 書くのは session ID、task ID、メモの id、件数、失敗の理由だけにし、タスクの subject、
// メモの title と detail、送った文面は書かない。
//
// 書式は `<RFC 3339 の時刻> <出来事> key=value …`。出来事:
//
//	ingest-task               Task 系ツールと TodoWrite を記録した (tool、written、removed)
//	ingest-task.failed        記録できなかった (tool、reason)
//	ingest-work               セッションの作業の記録を作った (event、created) か、SessionEnd で ended を書いた (event、ended)。SessionStart は毎回 (event、source、plugin_version。subagent の中で呼ばれたら agent_type も)。ターンごとの更新は書かない
//	ingest-work.failed        作業を記録できなかった (event、reason)
//	work.set                  作業の題を書き換えた (origin=human は人が直した、inferred=true は companion の推定)
//	work.set.failed           書き換えられなかった (origin / inferred、reason)
//	work.dismiss              終了したセッションの作業の記録と端点の辺を消した (from_session、edges)
//	work.dismiss.failed       作業の記録を消さなかった (ref、reason)
//	ref.dismiss               済んだ issue / PR を端点に持つ辺を消した (ref、edges)
//	ref.dismiss.failed        済んでいない参照の辺を消さなかった (ref、reason)
//	park.add                  メモを置いた (memo、created、task)
//	park.set                  メモの status を書き換えた (memo、from、to)
//	park.take                 セッションがメモの件に着手した (memo)
//	park.release              セッションが着手を返した (memo)
//	park.discard         古い open のメモをまとめて捨てた (days、memos、ids)
//	park.withdraw             置いたセッションが自分の open のメモを取り下げた (memo)
//	park.adopt                終了したセッションのタスク (from_session、task) か作業 (from_session、work=true) をメモにした (memo、created)
//	park.hand                 メモを生きているセッションか新しく起こすセッションへ渡した (memo、intent、repo、to、delivered、status、reason)
//	park.failed               park の操作が失敗した (op、reason)
//	lineage.failed            spawn か park hand が、起こした側と起こされた側の組を書けなかった (op、child、reason)
//	task.dismiss              終了したセッションのタスクの記録を消した (from_session、task)
//	task.dismiss.failed       タスクの記録を消さなかった (ref、reason)
//	tell                      セッションの入力欄に文面を打った (to、pane、delivered、reason)
//	focus                     セッションの pane の居る window を Rex.app に表示させた (to、pane、shown、reason)
//	mod.tool-register.failed  session.start で park か memo_acted の tool を登録できなかった (reason)
//	mod.notice                ファイルを触った tool の結果で model にメモを伝えた (tool、memos)
//	mod.notice.acted          伝えたメモに model が反応した (memo、action=fixing は直す前に着手を取った、release は返した、fixed は直した、considered は判断に使った。fixing と release は通ったかの ok、fixed は一覧から片付けたかの closed も)
//	mod.notice.failed         伝えるメモを選べなかった (reason)
//	mod.peers                 同じ repo で動くほかのセッションを model に伝えた (tool、sessions)
//	mod.peers.failed          同じ repo のセッションを読めなかった (reason)
//	mod.handoff.unlinked     SendMessage の宛先に依存の辺が無いことを model に伝えた (session)
//	mod.handoff.failed        SendMessage の宛先の辺を確かめる依存図を読めなかった (reason)
//	mod.open-app.failed       session.start で agent-tasks を開けなかった (reason)
//	mod.tab.renamed           共有の rex session のタブの名前を作業に合わせて付け直した
//	mod.tab.failed            タブの名前を問えなかったか付け直せなかった (reason)
//
// mod の出来事は同じ理由が続く間は書き直さない (hooks/log.ts)。
package eventlog

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/usadamasa/agents-daemon/internal/applog"
)

// field は 1 行に添える key=value。
type field struct {
	key   string
	value string
}

// f は value を文字列にした field を作る。
func f(key string, value any) field {
	return field{key: key, value: fmt.Sprint(value)}
}

// Path は現行のログのパス。housekeeping が rotate 済みのものを消すのにも使う。
func Path(stateDir string) string {
	return filepath.Join(stateDir, "logs", "events.log")
}

// write はログへ 1 行書く。CLI は短命なので、1 回開いて書いて閉じる。書けなくても本処理を
// 止めない (applog.Logger.Logf と同じ)。
//
// 並行する CLI の行は、O_APPEND と 1 行を 1 回の write で書くことで混ざらない。日付の境目で別の
// プロセスが先に退避した後でも、退避前に開いていたプロセスの行は退避したファイルへ入る。それは許す。
func (l Log) write(now func() time.Time, event string, fields ...field) {
	log := applog.NewLoggerFS(l.FS, Path(l.StateDir), now)
	defer func() { _ = log.Close() }()
	log.Logf("%s", format(event, fields))
}

func format(event string, fields []field) string {
	var b strings.Builder
	b.WriteString(event)
	for _, fd := range fields {
		b.WriteString(" ")
		b.WriteString(fd.key)
		b.WriteString("=")
		b.WriteString(quote(fd.value))
	}
	return b.String()
}

// quote は空白、制御文字、=、" を含む値と空の値を引用する。1 件が 1 行に収まり、key=value の区切りが崩れない。
func quote(v string) string {
	if v == "" || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == '=' || r == '"' || r == 0x7f }) {
		return strconv.Quote(v)
	}
	return v
}

var (
	eventPattern = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)
	keyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// validEvent は event が出来事の名前の形 (小文字、数字、`.`、`-`) かを返す。
func validEvent(event string) bool {
	return eventPattern.MatchString(event)
}

// parseFields は `key=value` の引数を読む。value は最初の = より後のすべて。
func parseFields(args []string) ([]field, error) {
	fields := make([]field, 0, len(args))
	for _, arg := range args {
		key, value, ok := strings.Cut(arg, "=")
		if !ok || !keyPattern.MatchString(key) {
			return nil, errors.New("key=value の形でない引数: " + strconv.Quote(arg))
		}
		fields = append(fields, field{key: key, value: value})
	}
	return fields, nil
}
