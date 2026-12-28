// Package handoffs は、セッションが起こした・渡した先の今の様子をまとめて引く (#866)。
//
// 作業を渡した側 (母艦) の model が `agents-daemon handoffs` で読む。範囲は系譜 (lineage) をたどって決めるので、
// 別の repo へ渡した先と、渡した先がさらに起こした先も載り、渡していないセッションは載らない。同じ repo のセッションを
// 親子を見ずに返す peers とは範囲が違う。題と活動は依存図と同じ規則 (live) で決める。
//
// 終了した先は、系譜の組が残っている間 (lineage の Retention) 載る。段数に上限は置かない。
package handoffs

import (
	"errors"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/live"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// List は req.SessionID のセッションが起こした・渡した先を、その先が起こした先まで含めて返す。並びは浅い順で、
// 同じ深さなら渡した順。
func List(p apppath.Paths, req protocol.HandoffsRequest) (protocol.HandoffList, error) {
	if req.SessionID == "" {
		return nil, errors.New("誰の渡した先かを決める session_id が無い")
	}
	out := protocol.HandoffList{}
	recs, err := lineage.New(p.StateDir()).List()
	if err != nil {
		return nil, err
	}
	descents := lineage.Descendants(recs, req.SessionID)
	if len(descents) == 0 {
		return out, nil
	}
	v, err := look(p)
	if err != nil {
		return nil, err
	}
	for _, d := range descents {
		out = append(out, v.handoff(d))
	}
	return out, nil
}

// view は渡した先の様子を引く材料。1 回の List で 1 度だけ読む。
type view struct {
	// seeing は daemon が動いていて、その daemon の書いた pane の一覧があるか。無ければ pane が無いことから終了を言えない。
	seeing   bool
	panes    map[string]*daemonstate.PaneStatus
	sessions map[string]ledger.Session
	names    map[string]string
	works    worklog.Store
	memos    []parking.Item
}

// look は status.json、台帳、statusline のセッション名、open のメモを読む。
func look(p apppath.Paths) (view, error) {
	pid, snap, err := daemonstate.Running(statefs.OS(), p)
	if err != nil {
		return view{}, err
	}
	running, updatedAt, panes := live.Panes(pid, snap)
	listed, err := ledger.New(p.StateDir()).List()
	if err != nil {
		return view{}, err
	}
	sessions := make(map[string]ledger.Session, len(listed))
	for _, s := range listed {
		sessions[s.SessionID] = s
	}
	names, err := sessioncontext.New(p.StateDir()).ListSessionNames()
	if err != nil {
		return view{}, err
	}
	memos, err := parking.New(p.StateDir()).Find("", parking.StatusOpen)
	if err != nil {
		return view{}, err
	}
	return view{
		seeing: running && updatedAt != nil, panes: panes, sessions: sessions, names: names,
		works: worklog.New(p.StateDir()), memos: memos,
	}, nil
}

// handoff は系譜の組 d の子のセッションの様子を埋める。
func (v view) handoff(d lineage.Descent) protocol.Handoff {
	id := d.Child
	h := protocol.Handoff{
		SessionID: id, Parent: d.Parent, Depth: d.Depth, Via: d.Via, Memo: d.Memo, HandedAt: d.CreatedAt,
		State: graph.StateUnknown, Prs: []string{}, Memos: v.placed(id),
	}
	s, known := v.sessions[id]
	if known {
		h.SessionName, h.CWD, h.Repo = s.Name, s.CWD, s.Repo
	}
	w, worked := v.works.Get(id)
	if worked {
		h.Title = live.WorkTitle(w, v.names[id])
		h.Prs = append(h.Prs, w.Prs...)
		if !known {
			h.CWD, h.Repo = w.CWD, w.Repo
		}
	} else if known {
		h.Title = live.PlaceName(s.CWD, v.names[id])
	}
	switch pane := v.panes[id]; {
	case pane != nil:
		var recorded []worklog.Record
		if worked {
			recorded = append(recorded, w)
		}
		h.State = live.Sessions(map[string]*daemonstate.PaneStatus{id: pane}, recorded)[id].Activity
		h.CWD, h.Branch = pane.CWD, gitrepo.Locate(pane.CWD).Branch
	case worked && worklog.Ended(w), v.seeing && (known || worked):
		h.State = graph.StateExited
	}
	return h
}

// placed は sessionID のセッションが置いた open のメモ。別のセッションが置いたメモにまとめたものも、足した source で
// 引ける。
func (v view) placed(sessionID string) []protocol.HandoffMemo {
	out := []protocol.HandoffMemo{}
	for _, item := range v.memos {
		for _, src := range item.Sources {
			if src.SessionID == sessionID {
				out = append(out, protocol.HandoffMemo{ID: item.ID, Title: item.Title})
				break
			}
		}
	}
	return out
}
