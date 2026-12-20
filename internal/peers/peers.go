// Package peers は同じ repo で動いているほかのセッションを引く (#88)。
//
// mod (hooks/peer-notice.ts) が tool の結果のたびに呼ぶので、依存図の全体は組まない。相手の repo は台帳 (ledger) から
// 引き、git は自分の repo と、載せる相手の branch を求めるときだけ起こす。
package peers

import (
	"slices"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/live"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// List は req.CWD と同じ repo で動いている、req.SessionID 以外のセッションを session ID の順に返す。題と活動は依存図と
// 同じ規則 (live) で決める。daemon がまだ台帳に書いていないセッションは載らず、次の tick の後に載る。
func List(p apppath.Paths, req protocol.PeersRequest) (protocol.RepoPeerList, error) {
	out := protocol.RepoPeerList{}
	pid, snap, err := daemonstate.Running(statefs.OS(), p)
	if err != nil {
		return nil, err
	}
	_, _, panes := live.Panes(pid, snap)
	delete(panes, req.SessionID)
	if len(panes) == 0 {
		return out, nil
	}
	sessions, err := ledger.New(p.StateDir()).List()
	if err != nil {
		return nil, err
	}
	names, err := sessioncontext.New(p.StateDir()).ListSessionNames()
	if err != nil {
		return nil, err
	}
	repo := gitrepo.RepoKey(req.CWD)
	works := worklog.New(p.StateDir())
	for _, s := range sessions {
		pane := panes[s.SessionID]
		if pane == nil || s.Repo != repo {
			continue
		}
		out = append(out, peer(s, pane, works, names[s.SessionID]))
	}
	slices.SortFunc(out, func(a, b protocol.RepoPeer) int { return strings.Compare(a.SessionID, b.SessionID) })
	return out, nil
}

// peer は台帳のセッション s の題、活動、branch を埋める。name は statusline の session_name。
func peer(s ledger.Session, pane *daemonstate.PaneStatus, works worklog.Store, name string) protocol.RepoPeer {
	title := live.PlaceName(pane.CWD, name)
	var recorded []worklog.Record
	if w, ok := works.Get(s.SessionID); ok {
		title = live.WorkTitle(w, name)
		recorded = append(recorded, w)
	}
	now := live.Sessions(map[string]*daemonstate.PaneStatus{s.SessionID: pane}, recorded)[s.SessionID]
	return protocol.RepoPeer{SessionID: s.SessionID, SessionName: s.Name, Title: title, State: now.Activity, CWD: pane.CWD, Branch: gitrepo.Locate(pane.CWD).Branch}
}
