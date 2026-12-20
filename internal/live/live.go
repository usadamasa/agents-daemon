// Package live は生きているセッションの今の様子を status.json の pane と作業の記録 (worklog) から導く。依存図 (deps) と
// 同じ repo のセッションの一覧 (peers) が、同じセッションを同じ活動と題で見せるためにここを使う。
package live

import (
	"path/filepath"
	"time"

	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// Panes は daemon が動いているか、status.json の更新時刻、生きているセッションの pane (session ID ごと) を返す。
// pid は動いている daemon の pid (0 なら動いていない)。前の daemon が残した status.json は使わない (status コマンドと
// 同じ判断)。
func Panes(pid int, snap *daemonstate.StatusSnapshot) (running bool, updatedAt *time.Time, panes map[string]*daemonstate.PaneStatus) {
	panes = map[string]*daemonstate.PaneStatus{}
	if pid == 0 {
		return false, nil, panes
	}
	if snap == nil || snap.PID != pid {
		return true, nil, panes
	}
	updated := snap.UpdatedAt
	for i := range snap.Panes {
		p := &snap.Panes[i]
		if p.SessionID != "" {
			panes[p.SessionID] = p
		}
	}
	return true, &updated, panes
}

// activity は生きているセッションの pane からセッションの活動 (graph の StateWorking など) を導く。pane を解釈する
// のはここだけで、ノードの状態は graph がこの活動と作業の進みから決める。
// cc-premise: 2.1.302 osc7501 agent_status は idle / working / blocked / done / error、blocked の kind は permission / question / auth
func activity(p *daemonstate.PaneStatus) string {
	switch multiplexer.AgentStatus(p.AgentStatus) {
	case multiplexer.AgentStatusBlocked:
		// permission 以外の待ち (auth、kind の無い dialog) も人の手を待つものとして permission に寄せる。
		if p.AgentKind == "question" {
			return graph.StateQuestion
		}
		return graph.StatePermission
	case multiplexer.AgentStatusError:
		return graph.StateError
	case multiplexer.AgentStatusDone, multiplexer.AgentStatusIdle:
		return graph.StateDone
	case multiplexer.AgentStatusWorking:
		return graph.StateWorking
	default:
		return graph.StateUnknown
	}
}

// Session は生きているセッションの活動 (Activity) と、Claude Code が申告した今の作業 (Message)。
type Session struct {
	Activity, Message string
}

// Sessions は生きているセッションごと (session ID → Session) に活動を 1 回だけ導く。works は作業の記録で、pane の写しより
// 後に prompt を受けたかを見るのに使う (promptedSince)。
func Sessions(panes map[string]*daemonstate.PaneStatus, works []worklog.Record) map[string]Session {
	bySession := make(map[string]worklog.Record, len(works))
	for _, w := range works {
		bySession[w.SessionID] = w
	}
	out := make(map[string]Session, len(panes))
	for id, p := range panes {
		act := activity(p)
		if act == graph.StateDone && promptedSince(bySession[id], p.LastTickAt) {
			act = graph.StateWorking
		}
		out[id] = Session{Activity: act, Message: p.AgentMessage}
	}
	return out
}

// promptedSince はセッションが observed (pane を写した時刻) より後に prompt を受け、まだ Stop していないか。
// pane の写しは daemon の tick ごとにしか新しくならず、UserPromptSubmit の記録はそれより先に届くので、写しの idle や
// done は prompt を受ける前のもの (#469)。写しが prompt より新しければ pane に従う (Esc で止めたターンは Stop が来ない)。
// cc-premise: 2.1.319 hooks ユーザーが中断したターンでは Stop が発火しない (hooks のドキュメント)
func promptedSince(w worklog.Record, observed time.Time) bool {
	if w.PromptedAt == nil || !w.PromptedAt.After(observed) {
		return false
	}
	return w.StoppedAt == nil || w.StoppedAt.Before(*w.PromptedAt)
}

// SummaryFor は status の作業に添える今の作業。セッションが今進めているのは進行中の作業だけなので、
// 未着手と完了の作業には添えない。タスクの subject と今の作業のずれに気付けるようにする (#157)。
// cc-premise: 2.1.302 osc7501 msg は作業中の作業、ターン後の要約、permission 待ちの approve <tool>: <command>
func (s Session) SummaryFor(status string) string {
	if status != "in_progress" {
		return ""
	}
	return s.Message
}

// WorkTitle は作業の記録の見せる題。記録に題が無ければ (prompt を打つ前の Stop) セッション名 (name) か cwd の末尾。
func WorkTitle(w worklog.Record, name string) string {
	if title := worklog.Title(w); title != "" {
		return title
	}
	return PlaceName(w.CWD, name)
}

// PlaceName は作業の記録の無いセッションの題。渡された側は TaskCreate しないことが多く、msg を題に
// すると最終ターンの要約になって何を渡したか読めないので、セッション名 (無ければ cwd の末尾) にする (#394)。
func PlaceName(cwd, name string) string {
	if name != "" {
		return name
	}
	return filepath.Base(cwd)
}
