// Package multiplexer は端末多重化ツールの pane 操作を表す interface と型を持つ。
//
// 実装は rex (backend/rex) の 1 つだけだが、interface は意図して残している (#73)。daemon / monitor / doctor / verify /
// simulate / spawn が rex の control API (接続と rex 固有の JSON) に直接依存しないための境界であり、テストが
// multiplexerfake を差し込む口でもある。複数 backend を抽象する目的の層ではない。
//
// Client は実装が満たす全部入りで、呼び手は要る method だけを自分の側で interface にして受ける (#301):
// monitor.Client (読む・送る)、daemon の multiplexerClient (それに列挙・端末の大きさ・到達性)、doctor.Client (到達性・
// 列挙・端末の大きさ)、verify.PaneClient (pane の情報・読む)、simulate の paneClient (読む・送る・pane の情報)、
// spawn.Host (session を起こす・pane の情報)。
// 包み (daemon の dry-run、simulate の所有 pane への限定) は呼び手の interface だけを実装すればよく、
// 使わない method の素通しを持たない。multiplexerfake.Client は全部を持つので、どの呼び手にも差し込める。
package multiplexer

import (
	"context"
	"strconv"
	"strings"
)

// AgentStatus は pane の agent の状態。rex では Claude Code 自身が OSC 7501 で申告する state を
// そのまま写す (rex は画面や process 名から補わない)。
type AgentStatus string

const (
	// AgentStatusIdle は入力待ちで、かつそのタブが focused UI で一度観測された状態。
	AgentStatusIdle AgentStatus = "idle"
	// AgentStatusWorking は作業中。この状態の pane には絶対に割り込まない。
	AgentStatusWorking AgentStatus = "working"
	// AgentStatusBlocked は Claude Code が「利用者の操作待ち」と自己申告した状態。permission prompt、
	// 利用者への質問、認証失敗、その他の dialog が開いている間 (kind の対応は
	// .claude/skills/changing-agents-daemon-internals/references/program-status.md)。
	AgentStatusBlocked AgentStatus = "blocked"
	// AgentStatusDone は idle と同じ実体だが、focused UI で未観測のままバックグラウンド作業が終わった状態。
	AgentStatusDone AgentStatus = "done"
	// AgentStatusError は Claude Code のターンが API error (rate limit を含む) で終わった状態。上限かどうかは transcript で
	// 決めるので daemon はこの値を判定には使わず、working でないことだけを見る (working の pane には触らない)。
	AgentStatusError AgentStatus = "error"
	// AgentStatusUnknown は agent は存在するが backend が分類できない状態。完了の証明にはならない。
	AgentStatusUnknown AgentStatus = "unknown"
)

// Placement は作った pane の置き場。session と window は畳むときに pane の ID だけでは引けない (pane が閉じた後にも
// 指す) ので、作った時点で返す。SessionID は ID で、label で指して作ったときも resolve した ID になる。
type Placement struct {
	SessionID string
	WindowID  string
	PaneID    string
}

// Pane は 1 pane 分の情報。agent が乗っていない素の shell pane では Agent と SessionID が空になる。
type Pane struct {
	// PaneID は rex の block ID。daemon が pane ごとの状態を持つ key にもなる。
	PaneID      string
	CWD         string
	Agent       string
	AgentStatus AgentStatus
	// AgentKind は blocked の種類 (record の kind)。AgentMessage は record の msg (作業中の要約、prompt の内容、
	// error の理由)。どちらも Claude Code の自己申告で、無ければ空。status / doctor / ログに出し、
	// AgentKind は monitor が再開送信を見送る判断にも使う。
	AgentKind    string
	AgentMessage string
	// SessionID は pane で動いている Claude セッションの ID (CLAUDE_CODE_SESSION_ID)。backend は statusline の記録
	// (context/) から埋め、紐づいていなければ空。daemon は空のものを PID で Claude Code の登録簿から補う。
	SessionID string
	// PID は pane の前景の process の pid。無ければ 0。Claude Code の登録簿 (sessions/<pid>.json) を引く鍵。
	PID           int
	TerminalTitle string
	// UnknownReason は agent の record があるのに使えず AgentStatus が unknown になった理由。空なら該当しない。
	// rex の版が変わって record の形が崩れたときに判定が黙って止まらないよう、daemon はログに、
	// doctor は pane 一覧に出す。
	UnknownReason string
	// Location は pane が居る session と window。backend が引けていなければゼロ値。依存図がセッションをまとめるのに使う。
	Location Location
	// LocationReason は backend が置き場を読めなかった理由 (応答の形の崩れを含む)。空なら読めているか、閉じた session
	// のように読む対象が無い。読めなくなっても前に読んだ Location は残るので、Location が古いことも表す。置き場が空な
	// ことと区別できるよう、daemon はログに出す。
	LocationReason string
}

// Location は pane の居る session と window の ID と label。window に置かれていない pane では Window が空。
// 比べられるよう (Pane を == で比べるテストがある) 値で持つ。
type Location struct {
	SessionID    string
	SessionLabel string
	WindowID     string
	WindowLabel  string
}

// RecordLabel は record の自己申告を 1 行にする (`agent_status=blocked kind=permission msg="approve …"`)。
// kind と msg は空なら出さない。daemon のログ、status、doctor、inspect が同じ形で出す。
func RecordLabel(p Pane) string {
	label := "agent_status=" + string(p.AgentStatus)
	if p.AgentKind != "" {
		label += " kind=" + p.AgentKind
	}
	if p.AgentMessage != "" {
		label += " msg=" + strconv.Quote(p.AgentMessage)
	}
	return label
}

// Claude Code が blocked の record に付ける kind のうち、利用者が答える prompt が開いているもの。
// 上限で止まった pane の record はこの kind では来ないので、列挙に無い kind (dialog 一般の kind 無し) は送信を止めない。
// cc-premise: 2.1.302 osc7501 blocked の kind は permission / question / auth。dialog 一般は kind 無し
const (
	AgentKindPermission = "permission"
	AgentKindQuestion   = "question"
	AgentKindAuth       = "auth"
)

// WaitingOnPrompt は pane が利用者の答えを待つ prompt で止まっているかを返す。
// この pane へ esc を送ると prompt を断り、Enter を送ると承認する。monitor の再開と tell が送信を見送る判断に使う。
func WaitingOnPrompt(p Pane) bool {
	if p.AgentStatus != AgentStatusBlocked {
		return false
	}
	switch p.AgentKind {
	case AgentKindPermission, AgentKindQuestion, AgentKindAuth:
		return true
	}
	return false
}

// IsClaudeAgent は pane が Claude Code の agent を持つかを判定する。agent の名前が claude か claude-code に
// 大文字小文字を無視して一致するときだけ真にする。部分一致にすると、名前に claude を含む別のプログラムへ再開を打つ。
func IsClaudeAgent(p Pane) bool {
	switch strings.ToLower(p.Agent) {
	case "claude", "claude-code":
		return true
	}
	return false
}

// PaneReadOptions は PaneRead の呼び出しオプション。
type PaneReadOptions struct {
	Lines int // 0 以下なら行数を指定しない
	// Styled は端末の制御シーケンス (SGR) を保ったまま読む。文字の見た目 (薄字) で区別が要るときだけ。
	Styled bool
}

// Geometry は pane の端末の大きさと、alternate screen (全画面のプログラムが切り替える、scrollback の無い画面) に
// いるか。alternate screen では PaneRead が返せるのは Rows 行まで (program-status.md「画面のモード」)。
type Geometry struct {
	Rows            int  `json:"rows"`
	Columns         int  `json:"columns"`
	AlternateScreen bool `json:"alternate_screen"`
}

// PremiseFinding は PremiseChecker の点検 1 件。OK が false なら前提が崩れている (doctor が ⚠ で出す)。
type PremiseFinding struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// PremiseChecker は多重化ツールの CLI に置いている前提 (応答の欄、exit code、flag) を、自分の pane に固定の
// コマンドを打って点検する口。doctor だけが使い、daemon の判定には関わらない。Client とは別にしてあるのは、
// 判定の経路 (daemon / monitor) とそのテスト (multiplexerfake) に点検の口を見せないため。実装は rex。
type PremiseChecker interface {
	// CheckPremises は paneID (自分の pane) と、そこから引いた session を使って点検し、
	// 1 点検 1 件で返す。点検の失敗は error でなく OK=false の finding にする。
	CheckPremises(ctx context.Context, paneID string) []PremiseFinding
}

// Watcher は多重化ツールの出来事を背後で購読し、PaneList を毎回の全列挙から購読の cache へ切り替える口。
// daemon だけが使う。doctor や inspect のような 1 回きりの呼び手は購読せず、全列挙のまま。Client とは別にしてあるのは、
// multiplexerfake と判定の経路に購読を持ち込まないため。実装は rex。
type Watcher interface {
	// Watch は購読を始めてすぐ戻る。ctx が終わるまで、切れるたびに張り直す。購読の失敗と張り直しは logf に書く。
	// 返す channel は ctx が終わって購読の後始末 (子プロセスの刈り取り) が済んだら閉じる。
	// PaneList と並ぶ前に 1 回だけ呼ぶ。
	Watch(ctx context.Context, logf func(format string, args ...any)) <-chan struct{}
}

// Client は多重化ツールが提供する pane 操作の全部入り。実装は rex.NewExecClient と multiplexerfake.Client の
// 2 つで、backend.Connect がこれを返す。呼び手はこの型で受けず、要る method だけの自分の interface で受ける
// (package doc)。
type Client interface {
	// PaneList は現在の全 pane を返す。
	PaneList(ctx context.Context) ([]Pane, error)
	// PaneGet は指定 pane の情報を返す。
	PaneGet(ctx context.Context, paneID string) (Pane, error)
	// PaneRead は pane の画面テキストを返す。
	PaneRead(ctx context.Context, paneID string, opts PaneReadOptions) (string, error)
	// PaneGeometry は pane の端末の大きさと画面を返す。毎 tick ではなく、上限の出来事の記録と doctor だけが呼ぶ。
	PaneGeometry(ctx context.Context, paneID string) (Geometry, error)
	// SendText は pane へリテラルテキストを送る (Enter は押さない)。
	SendText(ctx context.Context, paneID, text string) error
	// SendKeys は pane へキー入力を送る (例: "esc", "enter")。
	SendKeys(ctx context.Context, paneID string, keys ...string) error
	// Reachable は backend の server に到達できるかを確認する (doctor コマンド用)。
	// 到達できなければ理由を含む error を返す。
	Reachable(ctx context.Context) error
}
