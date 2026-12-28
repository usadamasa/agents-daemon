package live

import (
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// View は、セッションを 1 つずつ引く読み手 (peers、handoffs) が 1 回だけ読む材料。status.json の pane、statusline の
// セッション名、作業の記録を持つ。依存図は全部のセッションを組むので使わない。
type View struct {
	// Seeing は daemon が動いていて、その daemon の書いた pane の一覧があるか。false なら、pane が無いことから
	// セッションの終了を言えない。
	Seeing bool
	panes  map[string]*daemonstate.PaneStatus
	names  map[string]string
	works  worklog.Store
}

// Look は p の置き場から View を読む。
func Look(p apppath.Paths) (View, error) {
	pid, snap, err := daemonstate.Running(statefs.OS(), p)
	if err != nil {
		return View{}, err
	}
	running, updatedAt, panes := Panes(pid, snap)
	names, err := sessioncontext.New(p.StateDir()).ListSessionNames()
	if err != nil {
		return View{}, err
	}
	return View{Seeing: running && updatedAt != nil, panes: panes, names: names, works: worklog.New(p.StateDir())}, nil
}

// Alive は sessionID のセッションの pane が見えているか。作業の記録を読まずに答える。
func (v View) Alive(sessionID string) bool {
	return v.panes[sessionID] != nil
}

// Seen はセッション 1 つの今の様子。
type Seen struct {
	// Pane は生きているセッションの pane。見えていなければ nil。
	Pane *daemonstate.PaneStatus
	// Title は依存図の kind session のノードと同じ規則の題。作業の記録も置き場も引けなければ空。
	Title string
	// Activity は pane から導いた活動 (graph の StateWorking など)。pane が無ければ空。
	Activity string
	// Work は作業の記録。Worked が false なら無い。
	Work   worklog.Record
	Worked bool
}

// Session は sessionID のセッションの今の様子を返す。cwd は pane の無いセッションの置き場 (台帳の cwd。無ければ空) で、
// 作業の記録の無いセッションの題に使う。
func (v View) Session(sessionID, cwd string) Seen {
	seen := Seen{Pane: v.panes[sessionID]}
	name := v.names[sessionID]
	if seen.Pane != nil {
		cwd = seen.Pane.CWD
	}
	if cwd != "" || name != "" {
		seen.Title = PlaceName(cwd, name)
	}
	var recorded []worklog.Record
	if seen.Work, seen.Worked = v.works.Get(sessionID); seen.Worked {
		seen.Title = WorkTitle(seen.Work, name)
		recorded = append(recorded, seen.Work)
	}
	if seen.Pane != nil {
		seen.Activity = Sessions(map[string]*daemonstate.PaneStatus{sessionID: seen.Pane}, recorded)[sessionID].Activity
	}
	return seen
}
