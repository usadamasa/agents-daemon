// Package peers は同じ repo で動いているほかのセッションを引く (#88)。
//
// mod (hooks/peer-notice.ts) が tool の結果のたびに呼ぶので、依存図の全体は組まない。相手の repo は台帳 (ledger) から
// 引き、git は自分の repo と、載せる相手の branch を求めるときだけ起こす。
package peers

import (
	"slices"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/live"
	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// List は req.CWD と同じ repo で動いている、req.SessionID 以外のセッションを session ID の順に返す。題と活動は依存図と
// 同じ規則 (live) で決める。daemon がまだ台帳に書いていないセッションは載らず、次の tick の後に載る。
func List(p apppath.Paths, req protocol.PeersRequest) (protocol.RepoPeerList, error) {
	out := protocol.RepoPeerList{}
	view, err := live.Look(p)
	if err != nil {
		return nil, err
	}
	sessions, err := ledger.New(p.StateDir()).List()
	if err != nil {
		return nil, err
	}
	// 自分の repo は、生きているほかのセッションが居るときだけ求める (git を起こす)。
	repo, located := "", false
	for _, s := range sessions {
		if s.SessionID == req.SessionID || !view.Alive(s.SessionID) {
			continue
		}
		if !located {
			repo, located = gitrepo.RepoKey(req.CWD), true
		}
		if s.Repo != repo {
			continue
		}
		seen := view.Session(s.SessionID, s.CWD)
		out = append(out, protocol.RepoPeer{
			SessionID: s.SessionID, SessionName: s.Name, Title: seen.Title, State: seen.Activity,
			CWD: seen.Pane.CWD, Branch: gitrepo.Locate(seen.Pane.CWD).Branch,
		})
	}
	slices.SortFunc(out, func(a, b protocol.RepoPeer) int { return strings.Compare(a.SessionID, b.SessionID) })
	return out, nil
}
