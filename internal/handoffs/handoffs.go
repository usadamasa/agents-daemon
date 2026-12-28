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
	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/live"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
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
	src, err := read(p)
	if err != nil {
		return nil, err
	}
	for _, d := range descents {
		out = append(out, src.handoff(d))
	}
	return out, nil
}

// sources は渡した先の様子を引く材料。1 回の List で 1 度だけ読む。
type sources struct {
	view     live.View
	sessions map[string]ledger.Session
	memos    []parking.Item
}

// read は生きているセッションの様子、台帳、open のメモを読む。
func read(p apppath.Paths) (sources, error) {
	view, err := live.Look(p)
	if err != nil {
		return sources{}, err
	}
	listed, err := ledger.New(p.StateDir()).List()
	if err != nil {
		return sources{}, err
	}
	sessions := make(map[string]ledger.Session, len(listed))
	for _, s := range listed {
		sessions[s.SessionID] = s
	}
	memos, err := parking.New(p.StateDir()).Find("", parking.StatusOpen)
	if err != nil {
		return sources{}, err
	}
	return sources{view: view, sessions: sessions, memos: memos}, nil
}

// handoff は系譜の組 d の子のセッションの様子を埋める。
func (src sources) handoff(d lineage.Descent) protocol.Handoff {
	id := d.Child
	s, known := src.sessions[id]
	seen := src.view.Session(id, s.CWD)
	h := protocol.Handoff{
		SessionID: id, SessionName: s.Name, Parent: d.Parent, Depth: d.Depth, Via: d.Via, Memo: d.Memo, HandedAt: d.CreatedAt, Returned: d.Returned,
		Title: seen.Title, State: graph.StateUnknown, CWD: s.CWD, Repo: s.Repo, Prs: []string{}, Memos: src.placed(id),
	}
	if seen.Worked {
		h.Prs = append(h.Prs, seen.Work.Prs...)
		if !known {
			h.CWD, h.Repo = seen.Work.CWD, seen.Work.Repo
		}
	}
	switch {
	case seen.Pane != nil:
		h.State, h.CWD, h.Branch = seen.Activity, seen.Pane.CWD, gitrepo.Locate(seen.Pane.CWD).Branch
	case seen.Worked && seen.Work.EndedAt != nil, src.view.Seeing && (known || seen.Worked):
		h.State = graph.StateExited
	}
	return h
}

// placed は sessionID のセッションが置いた open のメモ。別のセッションが置いたメモにまとめたものも、足した source で
// 引ける。
func (src sources) placed(sessionID string) []protocol.HandoffMemo {
	out := []protocol.HandoffMemo{}
	for _, item := range src.memos {
		for _, s := range item.Sources {
			if s.SessionID == sessionID {
				out = append(out, protocol.HandoffMemo{ID: item.ID, Title: item.Title})
				break
			}
		}
	}
	return out
}
