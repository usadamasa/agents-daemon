// Package deps はタスクの記録 (tasklog)、status.json のスナップショット、セッションをまたぐ辺 (edge)、
// パーキングのメモ (parking) から依存図を組む (#134)。
//
// 依存図は 2 つを持つ。graph はタスクの依存の DAG (deps/graph)。repos は repo ごとの生きているセッションと
// open のメモで、アプリがメモの一覧を描き、メモを渡す宛先を選ぶのに使う。worktree の作業は main worktree の repo に入る。
// handed は保持期間の間の渡したメモで、宛先を図のノードか repo に解いて添える (deps/handed、#292)。
// ほかに、セッション台帳 (ledger) から最近動いた repo (recent_repos) を添え、アプリは新しいセッションを起こす repo の
// 候補にする (#309)。
//
// 読み手は依存図のアプリ (gui/) と、渡した宛先の辺を確かめる mod (hooks/handoff-notice.ts) で、`agents-daemon deps` の
// JSON を読む。並び順はここが持ち、読み手は受け取った順に描くだけにする (JSON を加工する処理はバイナリに持たせる、
// という AGENTS.md の決めごとに合わせる)。
package deps

import (
	"path/filepath"
	"sort"
	"time"

	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/deps/handed"
	"github.com/usadamasa/agents-daemon/internal/deps/names"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// Deps は `agents-daemon deps` が出す JSON の全体。形は protocol の schema が持つ。セッションの表示名はノードと
// 同じ規則で付け、StaleMemoDays は parking.StaleAfter の日数。
type Deps = protocol.DepsData

// input は依存図を組む材料。
type input struct {
	// PID は動いている daemon の pid。0 なら動いていない。
	PID      int
	Snapshot *daemonstate.StatusSnapshot
	Tasks    []record.Task
	Todos    []record.TodoList
	// Works はセッションの作業の記録 (worklog)。タスクの無いセッションのノードの材料で、終了したセッションも載る。
	Works []worklog.Record
	// Parking はメモ (status を問わない)。repo の memos には open のものだけを出し、タスクとの照合には全部を使う。
	Parking []parking.Item
	// Handed は保持期間の間の handed のメモ (parking.Store.Handed)。宛先を図の中で解いて Deps.Handed に出す。
	Handed []parking.Item
	// Edges はセッションをまたぐ辺 (edge)。
	Edges []edge.Edge
	// Locate は cwd の repo を決める。同じ cwd では 1 回だけ呼ぶ。
	Locate func(cwd string) gitrepo.Place
	// GitHubRepo は repo の鍵の owner/repo を決める。同じ repo では 1 回だけ呼ぶ。
	GitHubRepo func(repo string) string
	// SessionNames は session ID → セッション名 (statusline の session_name、sessioncontext.ListSessionNames)。
	SessionNames map[string]string
	// Sessions はセッション台帳 (ledger)。新しいセッションを起こす repo の候補 (Deps.RecentRepos) と、ノードの
	// session_name (ListAgents の名前) の元。
	Sessions []ledger.Session
	// RefStates は issue / PR の参照 → daemon が引いた状態 (refstate)。
	RefStates map[string]string
	// RefTitles は issue / PR の参照 → daemon が引いた題 (refstate)。
	RefTitles map[string]string
	// RefPRs は PR の参照 → daemon が引いた段 (refstate)。
	RefPRs map[string]refstate.PR
}

// build は依存図を組む。
func build(in input) Deps {
	d := Deps{Repos: []protocol.DepsRepo{}, StaleMemoDays: int(parking.StaleAfter / (24 * time.Hour))}
	var panes map[string]*daemonstate.PaneStatus
	d.DaemonRunning, d.UpdatedAt, panes = livePanes(in)
	d.RexPlacement = d.UpdatedAt != nil && in.Snapshot.RexPlacement
	cards := collect(in, panes)
	open := parking.Filter(in.Parking, "", parking.StatusOpen)
	display := names.Assign(sessionIDs(cards, open, in.Handed), in.SessionNames)
	for i := range cards {
		cards[i].Session = display[cards[i].SessionID]
	}
	l := locator{locate: in.Locate, cache: map[string]gitrepo.Place{}, recorded: recordedRepos(in.Works, in.Tasks, in.Todos), gitHubRepo: in.GitHubRepo, gitHubRepos: map[string]string{}}
	d.Repos = arrange(cards, open, handed.Repos(in.Handed), panes, display, in.SessionNames, l)
	d.RecentRepos = recentRepos(in.Sessions)
	d.Graph = graph.Build(graph.Input{
		Cards:        cards,
		Tasks:        in.Tasks,
		Todos:        in.Todos,
		Edges:        in.Edges,
		Memos:        in.Parking,
		Open:         open,
		SessionNames: in.SessionNames,
		PeerNames:    peerNames(in.Sessions),
		RefStates:    in.RefStates,
		RefTitles:    in.RefTitles,
		RefPRs:       in.RefPRs,
	})
	found := mentions(in, l)
	for i := range d.Graph.Nodes {
		n := &d.Graph.Nodes[i]
		n.Repo, _ = l.row(n.CWD)
		if p := panes[n.SessionID]; n.Live && p != nil {
			n.Rex = p.Rex
		}
		if n.Kind == graph.KindTask {
			n.Mentions = found.node(n.Key)
		}
	}
	for i := range d.Graph.Links {
		if e := d.Graph.Links[i].Edge; e != nil {
			d.Graph.Links[i].Mentions = found.edge(e.ID)
		}
	}
	order := columnOrder(d.Graph.Nodes, lastActive(in.Tasks, in.Todos, in.Works), func(cwd string) string {
		key, _ := l.row(cwd)
		return key
	})
	d.Graph.ColumnOrder = groupByRex(order, d.Graph.Nodes)
	r := handed.NewResolver(cards, d.Graph.Nodes, display, l.row)
	setSessionNodes(d.Graph.Nodes, r)
	d.Handed = handedMemos(in.Handed, display, panes, r)
	return d
}

// setSessionNodes は単体ビューのセッション名から移るノードを渡したメモの宛先と同じ規則で付ける (#506)。
// 移り先がそのノード自身なら付けない (押しても移らない chip になる)。
func setSessionNodes(nodes []protocol.GraphNode, r handed.Resolver) {
	for i := range nodes {
		n := &nodes[i]
		if n.SessionID == "" {
			continue
		}
		if key := r.Node(n.SessionID); key != n.Key {
			n.SessionNode = key
		}
	}
}

// handedMemos は渡したメモに図の中で解いた宛先を添えて並べる (handed)。
func handedMemos(memos []parking.Item, names map[string]string, panes map[string]*daemonstate.PaneStatus, r handed.Resolver) []protocol.HandedMemo {
	out := make([]protocol.HandedMemo, 0, len(memos))
	for _, m := range memos {
		// メモの repo は置いたときに repo の鍵へ解いてある (arrange と同じ)。
		out = append(out, protocol.HandedMemo{Memo: parkingCard(m, names, panes), Repo: m.Repo, RepoTitle: filepath.Base(m.Repo), To: r.To(m.HandedTo)})
	}
	handed.Sort(out)
	return out
}

// peerNames は台帳から session ID → ListAgents の名前を引く。名前の無いセッションは載せない。
func peerNames(sessions []ledger.Session) map[string]string {
	names := map[string]string{}
	for _, s := range sessions {
		if s.Name != "" {
			names[s.SessionID] = s.Name
		}
	}
	return names
}

// sessionIDs は作業、open のメモと渡したメモの source、渡したメモの宛先に出てくるセッション。
func sessionIDs(cards []graph.Card, open, handed []parking.Item) map[string]bool {
	ids := map[string]bool{}
	for _, c := range cards {
		ids[c.SessionID] = true
	}
	for _, memos := range [][]parking.Item{open, handed} {
		for _, m := range memos {
			for _, s := range m.Sources {
				ids[s.SessionID] = true
			}
		}
	}
	for _, m := range handed {
		if id, _ := parking.Destination(m.HandedTo); id != "" {
			ids[id] = true
		}
	}
	return ids
}

// livePanes は daemon が動いているか、status.json の更新時刻、生きているセッションの
// pane (session ID ごと) を返す。前の daemon が残した status.json は使わない (status コマンドと同じ判断)。
func livePanes(in input) (running bool, updatedAt *time.Time, panes map[string]*daemonstate.PaneStatus) {
	panes = map[string]*daemonstate.PaneStatus{}
	if in.PID == 0 {
		return false, nil, panes
	}
	if in.Snapshot == nil || in.Snapshot.PID != in.PID {
		return true, nil, panes
	}
	updated := in.Snapshot.UpdatedAt
	for i := range in.Snapshot.Panes {
		p := &in.Snapshot.Panes[i]
		if p.SessionID != "" {
			panes[p.SessionID] = p
		}
	}
	return true, &updated, panes
}

// collect はタスク、TodoWrite の項目、タスクの無いセッションの作業をノードの材料にする。表示名 (Session) は
// 呼び手が付ける。タスクの無いセッションは作業の記録 (work) から作り、生きていても終了していても載る (#368)。記録の無い
// 生きているセッション (plugin の更新前に起きたもの) は pane から作る。タスクがあっても生きていて進行中の作業が無ければ、
// セッションの活動の置き場として作業の記録からノードを作る (#489)。
func collect(in input, panes map[string]*daemonstate.PaneStatus) []graph.Card {
	var cards []graph.Card
	acts := activities(panes, in.Works)
	withTasks := map[string]bool{}
	inProgress := map[string]bool{}
	for _, t := range in.Tasks {
		withTasks[t.SessionID] = true
		inProgress[t.SessionID] = inProgress[t.SessionID] || t.Status == "in_progress"
		a, live := acts[t.SessionID]
		cards = append(cards, graph.Card{Key: ref.Task(t.SessionID, t.ID), Kind: graph.KindTask, TaskID: t.ID, Description: t.Description, Title: t.Subject, SessionID: t.SessionID,
			CWD: t.CWD, Live: live, Status: t.Status, Activity: a.act, Detail: a.detail, Summary: a.summaryFor(t.Status)})
	}
	for _, list := range in.Todos {
		withTasks[list.SessionID] = true
		a, live := acts[list.SessionID]
		for i, todo := range list.Todos {
			inProgress[list.SessionID] = inProgress[list.SessionID] || todo.Status == "in_progress"
			cards = append(cards, graph.Card{Key: ref.Todo(list.SessionID, i), Kind: graph.KindTodo, Title: todo.Content, SessionID: list.SessionID,
				CWD: list.CWD, Live: live, Status: todo.Status, Activity: a.act, Detail: a.detail, Summary: a.summaryFor(todo.Status)})
		}
	}
	withWork := map[string]bool{}
	for _, w := range in.Works {
		a, live := acts[w.SessionID]
		if withTasks[w.SessionID] && (inProgress[w.SessionID] || !live) {
			continue
		}
		withWork[w.SessionID] = true
		summary := w.Summary
		if live {
			summary = a.msg
		}
		cards = append(cards, graph.Card{Key: ref.SessionID(w.SessionID), Kind: graph.KindSession, Origin: workOrigin(w), Title: workTitle(w, in.SessionNames[w.SessionID]), Summary: summary,
			SessionID: w.SessionID, CWD: w.CWD, Live: live, Status: "in_progress", Activity: a.act, Detail: a.detail, StatusOnly: withTasks[w.SessionID]})
	}
	for id, p := range panes {
		if withTasks[id] || withWork[id] {
			continue
		}
		a := acts[id]
		cards = append(cards, graph.Card{Key: ref.SessionID(id), Kind: graph.KindSession, Origin: originPane, Title: sessionName(p, in.SessionNames[id]), Summary: a.msg, SessionID: id,
			CWD: p.CWD, Live: true, Status: "in_progress", Activity: a.act, Detail: a.detail})
	}
	return cards
}

// 題の出どころ (GraphNode.origin)。prompt / human は作業の記録の origin と同じ語で、inferred は推定の題を見せているとき、
// pane は作業の記録が無く pane の名前から付けたとき。
const (
	originInferred = "inferred"
	originPane     = "pane"
)

// workOrigin は作業の記録の見せる題の出どころ。
func workOrigin(w worklog.Record) string {
	switch {
	case w.Origin == worklog.OriginHuman:
		return worklog.OriginHuman
	case w.Inferred != "":
		return originInferred
	case w.Subject != "":
		return worklog.OriginPrompt
	default:
		return originPane
	}
}

// workTitle は作業の記録の見せる題。記録に題が無ければ (prompt を打つ前の Stop) セッション名か session ID。
func workTitle(w worklog.Record, name string) string {
	if title := worklog.Title(w); title != "" {
		return title
	}
	if name != "" {
		return name
	}
	return filepath.Base(w.CWD)
}

// sessionSubject はタスクの無いセッションの見出し。Claude Code が申告した今の作業 (作業中ならその作業、
// ターンを終えたら要約、permission 待ちなら approve <tool>: ...) を出し、申告が無ければ (起動直後、古い record)
// どのセッションかが分かるよう、セッション名 (name) か cwd の末尾にする。
// cc-premise: 2.1.302 osc7501 msg は作業中の作業、ターン後の要約、permission 待ちの approve <tool>: <command>
func sessionSubject(p *daemonstate.PaneStatus, name string) string {
	if p.AgentMessage != "" {
		return p.AgentMessage
	}
	return sessionName(p, name)
}

// sessionName は依存図のタスクの無いセッションのノードの題。渡された側は TaskCreate しないことが多く、msg を題に
// すると最終ターンの要約になって何を渡したか読めないので、セッション名 (無ければ cwd の末尾) にする (#394)。
// msg はノードの summary に回す。
func sessionName(p *daemonstate.PaneStatus, name string) string {
	if name != "" {
		return name
	}
	return filepath.Base(p.CWD)
}

// arrange は生きているセッションとメモを repo へ分けて並べる。セッションは作業の cwd の repo に入る (タスクの無い
// セッションは pane の cwd)。destinations は渡したメモの宛先の repo のパスで、セッションもメモも無くても repo に
// する。names はセッションの表示名、sessions は session ID → セッション名。
func arrange(cards []graph.Card, memos []parking.Item, destinations []string, panes map[string]*daemonstate.PaneStatus, names, sessions map[string]string, l locator) []protocol.DepsRepo {
	type entry struct {
		repo *protocol.DepsRepo
		// subjects はこの repo のセッションごとの見出しの候補。
		subjects map[string]*subjectPick
	}
	byRepo := map[string]*entry{}
	repoOf := func(key, title string) *entry {
		e, ok := byRepo[key]
		if !ok {
			e = &entry{repo: &protocol.DepsRepo{Repo: key, Title: title, Sessions: []protocol.DepsSession{}, Memos: []protocol.ParkingCard{}}, subjects: map[string]*subjectPick{}}
			byRepo[key] = e
		}
		return e
	}
	for _, c := range cards {
		e := repoOf(l.row(c.CWD))
		if !c.Live {
			continue
		}
		pick, ok := e.subjects[c.SessionID]
		if !ok {
			pick = &subjectPick{}
			e.subjects[c.SessionID] = pick
		}
		pick.offer(c)
	}
	for _, m := range memos {
		e := repoOf(m.Repo, filepath.Base(m.Repo))
		e.repo.Memos = append(e.repo.Memos, parkingCard(m, names, panes))
	}
	for _, path := range destinations {
		repoOf(l.row(path))
	}
	out := make([]protocol.DepsRepo, 0, len(byRepo))
	for _, e := range byRepo {
		e.repo.GithubRepo = l.github(e.repo.Repo)
		for id, pick := range e.subjects {
			subject := pick.title
			if !pick.found {
				subject = sessionSubject(panes[id], sessions[id])
			}
			e.repo.Sessions = append(e.repo.Sessions, protocol.DepsSession{SessionID: id, Session: names[id], Subject: subject, Live: true})
		}
		// tick ごとに並びが揺れないよう、表示名、session ID の順に並べる。宛先のボタンはこの順に出る。
		sort.Slice(e.repo.Sessions, func(i, j int) bool {
			a, b := e.repo.Sessions[i], e.repo.Sessions[j]
			if a.Session != b.Session {
				return a.Session < b.Session
			}
			return a.SessionID < b.SessionID
		})
		out = append(out, *e.repo)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].Repo < out[j].Repo
	})
	return out
}

// subjectPick は repo の中のセッション 1 つの見出しを選ぶ。進行中のタスク、進行中の TodoWrite の項目の順に選び、
// 同じ種類なら Key の順 (graph.KeyLess) で最初のもの。どちらも無ければ (found が false) 呼び手が pane の今の作業、
// セッション名、cwd の末尾に倒す (sessionSubject)。どの作業が先に来ても同じものを選ぶ。
type subjectPick struct {
	found bool
	rank  int
	key   string
	title string
}

// subjectRank は見出しに選ぶ順。進行中でないものは選ばない (ok が false)。作業の記録から作ったセッションのノードは
// 見せる題をそのまま見出しにし、記録の無いセッション (origin pane) は呼び手が sessionSubject に倒す。
func subjectRank(c graph.Card) (rank int, ok bool) {
	if c.Status != "in_progress" {
		return 0, false
	}
	switch c.Kind {
	case graph.KindTask:
		return 0, true
	case graph.KindTodo:
		return 1, true
	case graph.KindSession:
		return 2, c.Origin != originPane
	default:
		return 0, false
	}
}

func (s *subjectPick) offer(c graph.Card) {
	rank, ok := subjectRank(c)
	if !ok {
		return
	}
	if s.found && (rank > s.rank || (rank == s.rank && !graph.KeyLess(c.Key, s.key))) {
		return
	}
	*s = subjectPick{found: true, rank: rank, key: c.Key, title: c.Title}
}

// parkingCard はメモを repo の memos の 1 つにする。sources は新しい順に並べる。
func parkingCard(m parking.Item, names map[string]string, panes map[string]*daemonstate.PaneStatus) protocol.ParkingCard {
	c := protocol.ParkingCard{ID: m.ID, Kind: m.Kind, Origin: m.Origin, Title: m.Title, Detail: m.Detail, Files: m.Files, DefaultTaken: m.DefaultTaken, Sources: []protocol.ParkingSource{}}
	for _, s := range m.Sources {
		var task string
		if s.TaskID != "" {
			task = ref.Task(s.SessionID, s.TaskID)
		}
		c.Sources = append(c.Sources, protocol.ParkingSource{SessionID: s.SessionID, TaskRef: task, Session: names[s.SessionID], Live: panes[s.SessionID] != nil, Detail: s.Detail, At: s.At})
	}
	sort.SliceStable(c.Sources, func(i, j int) bool { return c.Sources[i].At.After(c.Sources[j].At) })
	return c
}
