// Package graph はタスクの記録と生きているセッションから、セッションをまたぐタスクの依存の DAG を組む (#134)。
// ノードの材料 (Card) と repo ごとのセッションを組むのは deps パッケージ、段・下流・待ちの輪・鎖の数え方は
// graph/dag が持つ。
package graph

import (
	"sort"
	"strconv"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/deps/graph/dag"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

// ノードの種類。KindRef 以外は Card の種類と同じ。
const (
	KindTask    = "task"    // TaskCreate で作られたタスク
	KindTodo    = "todo"    // TodoWrite のリストの 1 項目
	KindSession = "session" // タスクの無い、または進行中の作業が無い生きているセッションの作業 (題は作業の記録から。記録が無ければセッションの名前)
	// KindRef は辺の端点の参照だけがあるノード (まだ起きていないセッション、issue / PR、タスクを作らずに終了したセッション)。
	// Key は端点の参照そのもの。終了したセッションは名前で引いても sid:<session_id> を Key にし、名前と session ID の
	// どちらで書いた辺も同じノードに集める。
	KindRef = "ref"
)

// ノードの状態。語は OSC 7501 の state / kind と Task 系ツールの status に合わせる (#134)。working から unknown の
// 7 つ (pending、completed、exited を除く) はセッションの活動 (Card.Activity) の語も兼ねる。pane から活動を導くのは
// deps パッケージの activity。
const (
	StateWorking    = "working"
	StateDone       = "done"
	StateQuestion   = "question"
	StatePermission = "permission"
	StateError      = "error"
	StateLimit      = "limit" // daemon が上限の解除を待っている (OSC 7501 には無い)
	StatePending    = "pending"
	StateCompleted  = "completed"
	StateExited     = "exited" // セッションが終了していて、未完了のまま残った
	// StateExternal は daemon がまだ状態を引けていない外部の参照 (issue / PR)。済んだかどうか分からないので、
	// 原因の鎖に選ばず、末端の完了ノードを残す上流にも数えない。
	// merged / closed (completed で閉じた issue) と引けた参照は StateCompleted にする (#416)。
	StateExternal = "external"
	// StateWaiting は daemon が引いて open だった外部の参照。済んでいないと分かっているので、原因の鎖に選び、
	// 末端の完了ノードを残す上流にも数える (#471)。止まってはいない (マージを待っているだけ)。
	StateWaiting = "waiting"
	// StateDropped は待っていたものが届かずに閉じた外部の参照 (マージせずに閉じた PR、not planned / duplicate で
	// 閉じた issue)。完了にせず、下流を止めている人の手当ての要るノードにする (付け替えるか `edge rm` する)。
	StateDropped = "dropped"
	// StateUnknown はセッションは生きているが状態を分類できない (申告の前、古い record)。作業中とは限らないので
	// working に倒さない。
	StateUnknown = "unknown"
)

// 辺の出どころ。
const (
	LinkTask = "task" // 同じセッションの Task の blockedBy
	LinkEdge = "edge" // 渡す側が `agents-daemon edge add` で書いた辺 (edge)
)

// halted は自分では進まないノードの状態。セッション自身が人の手か時間を待っている・失敗した、または待っていた
// 外部の参照が取りやめになった。
var halted = map[string]bool{StateQuestion: true, StatePermission: true, StateLimit: true, StateError: true, StateDropped: true}

// DAG の形は protocol の schema が持つ。組み方の規則はここが持つ:
//   - ノードはタスク 1 つで、同じセッションの blockedBy と edge list の辺を 1 つにする
//   - Nodes は下流の多い順 (同じなら Key の順)、Links は before、after の Key の順
//   - LongestChain は止まっているノード (待ちの輪を含む) から数え、止まっているノードが無ければ空
//   - BlockedBy は完了していない上流を、止まっているもの、進行中のものの順に選ぶ。Memos は消えたメモの id を落とす
//   - before 側の sid: の端点が末端のタスクを複数持つと、末端をセッションのノード (sid:) に集め、辺の記録は
//     そのノードからの 1 本にする (#405)。after 側の sid: は根のタスクの数だけの Link になる。導いた辺の after 側の
//     sid: は末端 (または活動の置き場) の 1 つのノードにする (#808)
//   - 線の 1 本も引かれない終了したセッションの置き場のノードは図に載せない。相手がすべて完了した置き場は完了を隠した図から外す (#455)
type (
	// Graph はセッションをまたぐタスクの依存の DAG (#134)。
	Graph = protocol.DepsGraph
	// Node はノード 1 つ。
	Node = protocol.GraphNode
	// MemoRef はタスクが扱うメモ 1 つ。
	MemoRef = protocol.MemoRef
)

// Card はノードにする作業 1 つ (タスク、TodoWrite の項目、タスクの無いセッションの作業)。
type Card struct {
	// Key は依存図で一意な識別子 (task:、todo:、sid: の Ref)。
	Key  string
	Kind string
	// Origin は kind session の題の出どころ (prompt / inferred / human / pane)。ほかの kind は空。
	Origin string
	// TaskID と Description は kind task のタスクの ID と description。
	TaskID      string
	Description string
	Title       string
	// Summary はセッションが Claude Code に申告した今の作業。kind session の Card と、進行中のタスクと TodoWrite の項目に持つ。
	Summary   string
	SessionID string
	// Session はセッションの表示名。CWD は作業の cwd (タスクの記録の cwd、無ければ pane の cwd)。
	Session string
	CWD     string
	Live    bool
	// Status はタスクの status (タスクの無いセッションは in_progress)。
	Status string
	// Activity はセッションの活動 (StateWorking、StateDone、StateQuestion、StatePermission、StateError、StateLimit、
	// StateUnknown のどれか)。生きていなければ空。Detail はその補足 (上限の解除時刻)。
	Activity string
	Detail   string
	// StatusOnly はタスクのあるセッションの活動の置き場のノード。辺の sid: の端点はタスクのノードへ解く。
	StatusOnly bool
}

// Input はグラフを組む材料。
type Input struct {
	Cards []Card
	Tasks []record.Task
	Todos []record.TodoList
	// Edges はセッションをまたぐ辺 (edge)。
	Edges []edge.Edge
	// Memos はメモ (status を問わない)。タスクの description との照合に使う。Open はそのうち open のもの。
	Memos []parking.Item
	Open  []parking.Item
	// SessionNames は session ID → セッション名 (statusline の session_name)。ノードの表示名と題に使う。
	SessionNames map[string]string
	// PeerNames は session ID → ListAgents の名前 (台帳)。ノードの SessionName (SendMessage の宛先に書く形) に使う。
	PeerNames map[string]string
	// RefStates は issue / PR の参照 → daemon が引いた状態 (refstate)。
	RefStates map[string]string
	// RefTitles は issue / PR の参照 → daemon が引いた題 (refstate)。
	RefTitles map[string]string
	// RefPRs は PR の参照 → daemon が引いた段 (refstate)。
	RefPRs map[string]refstate.PR
}

// builder はグラフを組む途中の状態。
type builder struct {
	in    Input
	nodes map[string]*Node
	// bySession はセッションのタスク (と TodoWrite の項目、タスクの無いセッション) のノードの Key。
	bySession map[string][]string
	// statusOnly は末端を集めていない活動の置き場のノードの Key (Card.StatusOnly)。bySession には入れない。
	statusOnly map[string]bool
	// activity はセッションが生きていればその活動 (Card.Activity)。末端を集めるセッションのノードの状態に使う。
	activity map[string]string
	links    []protocol.GraphLink
	seen     map[[2]string]bool
}

// Build は Cards からノードを、blockedBy と辺の記録から Links を組み、段・下流・鎖を数える。
func Build(in Input) Graph {
	g := &builder{in: in, nodes: map[string]*Node{}, bySession: map[string][]string{}, statusOnly: map[string]bool{}, activity: map[string]string{}, seen: map[[2]string]bool{}}
	for _, c := range in.Cards {
		g.addCard(c)
	}
	g.linkBlockedBy()
	g.linkEdges()
	g.dropUnlinkedExited()
	return g.finish()
}

func (g *builder) addCard(c Card) {
	n := &Node{Key: c.Key, Kind: c.Kind, Title: c.Title, Origin: c.Origin, Summary: c.Summary, Endpoint: c.Kind != KindTodo, CWD: c.CWD, TaskID: c.TaskID, Description: c.Description, SessionID: c.SessionID,
		Session: c.Session, SessionName: g.in.PeerNames[c.SessionID], Live: c.Live, Memos: []MemoRef{}}
	n.State = nodeState(c.Status, c.Live, c.Activity)
	if n.State == StateLimit {
		n.Detail = c.Detail
	}
	g.nodes[n.Key] = n
	if c.StatusOnly {
		g.statusOnly[n.Key] = true
	} else {
		g.bySession[n.SessionID] = append(g.bySession[n.SessionID], n.Key)
	}
	if c.Live {
		g.activity[c.SessionID] = c.Activity
	}
}

// nodeState は作業の進み (タスクの status)、セッションが生きているか、セッションの活動からノードの状態を決める。
// 進行中の作業だけがセッションの活動をそのまま映す。
func nodeState(progress string, live bool, activity string) string {
	switch {
	case progress == "completed":
		return StateCompleted
	case !live:
		return StateExited
	case progress != "in_progress":
		return StatePending
	default:
		return activity
	}
}

// markStuck は止まっているかを付ける。Halted はセッション自身が人の手か時間を待っているか失敗した状態、Stuck は
// それに完了していない待ちの輪を足したもの (輪も人が解かないと進まない)。
func markStuck(n *Node) {
	n.Halted = halted[n.State]
	n.Stuck = n.Halted || (n.Deadlock && n.State != StateCompleted)
}

// linkBlockedBy は同じセッションの blockedBy を辺にする。記録に無い blocker は描かない。
func (g *builder) linkBlockedBy() {
	for _, t := range g.in.Tasks {
		for _, id := range t.BlockedBy {
			g.link(ref.Task(t.SessionID, id), ref.Task(t.SessionID, t.ID), LinkTask, nil)
		}
	}
}

// linkEdges は辺の記録の端点をノードに解決して辺にする。before 側は末端 (複数ならセッションのノード)、after 側は
// 根のタスクにつなぐ。daemon が導いた PR からの辺は、PR が済まないとセッションの作業を終えられないことを表すので、
// after 側も末端につなぐ (derivedSink)。note は edge add で書いた補足だけで、daemon が引いた issue / PR の題は参照のノードの題に出す。
func (g *builder) linkEdges() {
	for _, e := range g.in.Edges {
		befores := g.resolve(e.Before, g.sinkHub)
		pick := g.roots
		if e.Derived {
			pick = g.derivedSink
		}
		afters := g.resolve(e.After, pick)
		via := &protocol.EdgeRecord{ID: e.ID, Before: e.Before, After: e.After, Note: e.Note}
		for _, b := range befores {
			for _, a := range afters {
				g.link(b, a, LinkEdge, via)
			}
		}
	}
}

// dropUnlinkedExited は線の引かれなかった終了したセッションの置き場のノードを図から外す (#455)。辺の記録は消さない。
// 作業の記録やタスクから作ったノード (Kind が KindRef でない) は線が無くても残す。
func (g *builder) dropUnlinkedExited() {
	linked := map[string]bool{}
	for _, l := range g.links {
		linked[l.Before], linked[l.After] = true, true
	}
	for key, n := range g.nodes {
		if n.Kind == KindRef && n.State == StateExited && !linked[key] {
			delete(g.nodes, key)
		}
	}
}

// link は before → after を足す。どちらかのノードが無い辺、自分自身への辺、既にある辺は足さない。
func (g *builder) link(before, after, kind string, via *protocol.EdgeRecord) {
	pair := [2]string{before, after}
	if g.nodes[before] == nil || g.nodes[after] == nil || before == after || g.seen[pair] {
		return
	}
	g.seen[pair] = true
	g.links = append(g.links, protocol.GraphLink{Before: before, After: after, Kind: kind, Edge: via})
}

// resolve は端点の参照をノードの Key にする。sid: はセッションのノードのうち pick (根か末端) が選んだもの。
// session:<名前> は daemon がまだセッションに結びつけていない端点で (edge の Bind)、名前の置き場の
// ノードにする。ノードが無い参照は置き場のノードを作る。
func (g *builder) resolve(ep edge.Endpoint, pick func(sessionID string) []string) []string {
	kind, rest, _ := strings.Cut(ep.Ref, ":")
	switch kind {
	case "task":
		return []string{ep.Ref}
	case "session":
		return []string{g.placeholder(ep.Ref, ep.CWD, rest, "", StatePending)}
	case "sid":
		return g.sessionKeys(rest, ep.CWD, pick)
	}
	key := g.placeholder(ep.Ref, ep.CWD, ep.Ref, "", StatePending)
	if it, ok := ref.ParseItem(ep.Ref); ok {
		n := g.nodes[key]
		n.Title, n.State, n.RefKind, n.RefLabel = it.Title(), StateExternal, it.Kind, it.Title()
		if t := g.in.RefTitles[ep.Ref]; t != "" {
			n.Title = t
		}
		switch s := g.in.RefStates[ep.Ref]; {
		case refstate.Done(s):
			n.State = StateCompleted
		case s == refstate.StateDropped:
			n.State = StateDropped
		case s == refstate.StateOpen:
			n.State = StateWaiting
			n.PrStages = prStages(g.in.RefPRs[ep.Ref])
		}
	}
	return []string{key}
}

// prStages は open の PR の段を、次に手を動かすものから順に返す。先頭を箱に出す。段はノードの状態を変えない
// (マージを待っているだけで、下流の止まり方は PR の中身によらない)。
func prStages(p refstate.PR) []string {
	var out []string
	for _, s := range []struct {
		on    bool
		stage string
	}{
		{p.CI == refstate.CIFailing, "ci_failing"},
		{p.Merge == refstate.MergeConflicting, "conflicting"},
		{p.Draft, "draft"},
		{p.Review == refstate.ReviewChangesRequested, "changes_requested"},
		{p.Review == refstate.ReviewRequired, "review_required"},
		{p.CI == refstate.CIRunning, "ci_running"},
		{p.Merge == refstate.MergeBehind, "behind"},
		{p.Merge == refstate.MergeClean && !p.Draft, "mergeable"}, // Draft でも mergeStateStatus は CLEAN を返す
		{p.CI == refstate.CIPassing, "ci_passing"},
		{p.Review == refstate.ReviewApproved, "approved"},
	} {
		if s.on {
			out = append(out, s.stage)
		}
	}
	return out
}

// sessionKeys はセッションのノードのうち pick が選んだものの Key。ノードが無ければ sid: の置き場のノードを作る。
func (g *builder) sessionKeys(sessionID, cwd string, pick func(sessionID string) []string) []string {
	if keys := pick(sessionID); len(keys) > 0 {
		return keys
	}
	// タスクがすべて輪になっていて根も末端も無い。
	if keys := g.bySession[sessionID]; len(keys) > 0 {
		return keys
	}
	// タスクを作らずに終了したセッション。下流が止まっていることを見せる。線が引かれなければ dropUnlinkedExited が外す。
	key := ref.SessionID(sessionID)
	title := g.in.SessionNames[sessionID]
	if title == "" {
		title = key
	}
	return []string{g.placeholder(key, cwd, title, sessionID, StateExited)}
}

// placeholder は参照を Key にした置き場のノードを作り (既にあればそのまま)、Key を返す。
func (g *builder) placeholder(key, cwd, title, sessionID, state string) string {
	if g.nodes[key] == nil {
		n := &Node{Key: key, Kind: KindRef, State: state, Title: title, Endpoint: true, CWD: cwd, SessionID: sessionID, Memos: []MemoRef{}}
		if sessionID != "" {
			n.Session, n.SessionName = g.in.SessionNames[sessionID], g.in.PeerNames[sessionID]
		}
		g.nodes[key] = n
	}
	return key
}

// roots はセッションのノードのうち、同じセッションの blockedBy で止められていないもの。
func (g *builder) roots(sessionID string) []string {
	return g.sessionEnds(sessionID, func(l protocol.GraphLink) string { return l.After })
}

// sinkHub は before 側の sid: の端点のノード。末端が 1 つならそのノード、複数あるなら末端 (輪で末端が無ければ
// セッションのノード全部) を sid:<id> のノードに集めてそれを返す。どの末端を待つ辺かは記録に無いので、末端の全部と
// 組み合わせると辺の記録 1 つが末端の数だけ線になる (#405)。活動の置き場のノードは、末端がすべて完了なら集めない。
// 状態がセッションの活動のままなので、集めると済んだ作業の下流を止めてしまう。導いた辺の after 側は derivedSink が解く。
func (g *builder) sinkHub(sessionID string) []string {
	key := ref.SessionID(sessionID)
	if g.nodes[key] != nil && !g.statusOnly[key] {
		// 集めたノード、タスクの無い生きているセッション、終了した置き場のどれか。
		return []string{key}
	}
	keys := g.sinks(sessionID)
	if len(keys) == 0 {
		keys = g.bySession[sessionID]
	}
	if len(keys) <= 1 {
		return keys
	}
	state := StateCompleted
	for _, k := range keys {
		if g.nodes[k].State != StateCompleted {
			state = nodeState("in_progress", g.activity[sessionID] != "", g.activity[sessionID])
			break
		}
	}
	if state == StateCompleted && g.statusOnly[key] {
		return keys
	}
	title := g.in.SessionNames[sessionID]
	if title == "" {
		title = key
	}
	hub := g.placeholder(key, g.nodes[keys[0]].CWD, title, sessionID, state)
	delete(g.statusOnly, hub)
	g.nodes[hub].Live = g.activity[sessionID] != ""
	for _, k := range keys {
		g.link(k, hub, LinkTask, nil)
	}
	return []string{hub}
}

// derivedSink は導いた辺の after 側の sid: の端点のノード。末端がすべて完了で活動の置き場のノードがあれば、
// 置き場をそのまま返す (#808)。止められているのはまだ動いているセッションなので、完了した末端へ分けない。
// 置き場は集めずに残し、before 側の sinkHub の規則 (済んだ末端を集めない) を辺の記録の順によらず保つ。
func (g *builder) derivedSink(sessionID string) []string {
	key := ref.SessionID(sessionID)
	if !g.statusOnly[key] {
		return g.sinkHub(sessionID)
	}
	keys := g.sinks(sessionID)
	if len(keys) == 0 {
		keys = g.bySession[sessionID]
	}
	for _, k := range keys {
		if g.nodes[k].State != StateCompleted {
			return g.sinkHub(sessionID)
		}
	}
	return []string{key}
}

// sinks はセッションのノードのうち、同じセッションのどのノードも止めていないもの。
func (g *builder) sinks(sessionID string) []string {
	return g.sessionEnds(sessionID, func(l protocol.GraphLink) string { return l.Before })
}

func (g *builder) sessionEnds(sessionID string, side func(protocol.GraphLink) string) []string {
	inner := map[string]bool{}
	for _, l := range g.links {
		if l.Kind == LinkTask {
			inner[side(l)] = true
		}
	}
	var out []string
	for _, key := range g.bySession[sessionID] {
		if !inner[key] {
			out = append(out, key)
		}
	}
	return out
}

// finish は段・下流・原因の鎖・メモの数を数え、ノードと辺を並べる。
func (g *builder) finish() Graph {
	pairs := make([][2]string, 0, len(g.links))
	for _, l := range g.links {
		pairs = append(pairs, [2]string{l.Before, l.After})
	}
	a := dag.New(pairs, KeyLess)
	// 原因の鎖に選ぶ上流。まだ引いていない外部の参照は済んだか分からないので選ばない。
	open := func(key string) bool { s := g.nodes[key].State; return s != StateCompleted && s != StateExternal }
	rankOf := func(key string) int { return rank(g.nodes[key].State) }
	out := Graph{Nodes: make([]Node, 0, len(g.nodes)), Links: g.links, LongestChain: []string{}}
	memos := g.mentionedMemos()
	for key, n := range g.nodes {
		down, cyclic := a.Reach(key)
		n.Depth = a.Depth(key)
		n.Downstream = len(down)
		n.Deadlock = cyclic
		markStuck(n)
		n.BlockedBy = a.Cause(key, open, rankOf)
		n.Parked = parked(*n, g.in.Open)
		n.Memos = append(n.Memos, memos[key]...)
		out.Nodes = append(out.Nodes, *n)
	}
	sort.Slice(out.Nodes, func(i, j int) bool {
		if out.Nodes[i].Downstream != out.Nodes[j].Downstream {
			return out.Nodes[i].Downstream > out.Nodes[j].Downstream
		}
		return KeyLess(out.Nodes[i].Key, out.Nodes[j].Key)
	})
	if out.Links == nil {
		out.Links = []protocol.GraphLink{}
	}
	sort.Slice(out.Links, func(i, j int) bool {
		if out.Links[i].Before != out.Links[j].Before {
			return KeyLess(out.Links[i].Before, out.Links[j].Before)
		}
		return KeyLess(out.Links[i].After, out.Links[j].After)
	})
	for _, n := range out.Nodes {
		if n.Stuck {
			out.LongestChain = a.Longest(n.Key)
			break
		}
	}
	order := make([]string, 0, len(out.Nodes))
	for _, n := range out.Nodes {
		order = append(order, n.Key)
	}
	out.Folded = g.fold(a, order, pairs)
	return out
}

// fold は完了したノードを隠した図を組む (#392)。隠したノードを通り抜けていた辺は畳んで残し、段はこの図の辺で
// 数え直す (#395。全部の図の段のままだと、隠したノードの段が空いて線が伸びる)。
func (g *builder) fold(a *dag.Graph, order []string, pairs [][2]string) protocol.FoldedGraph {
	// 終了の置き場は見せる相手があるときだけ見せるので、ほかのノードを先に決める。
	shown := map[string]bool{}
	for _, key := range order {
		if !g.exitedRef(key) && g.shownWhenFolded(a, key) {
			shown[key] = true
		}
	}
	var exited []string
	for _, key := range order {
		if g.exitedRef(key) && g.exitedInUse(a, key, shown) {
			exited = append(exited, key)
		}
	}
	for _, key := range exited {
		shown[key] = true
	}
	keys := make([]string, 0, len(order))
	for _, key := range order {
		if shown[key] {
			keys = append(keys, key)
		}
	}
	links := a.Fold(order, func(key string) bool { return shown[key] })
	if links == nil {
		links = []protocol.FoldedLink{}
	}
	shownPairs := make([][2]string, 0, len(pairs)+len(links))
	for _, p := range pairs {
		if shown[p[0]] && shown[p[1]] {
			shownPairs = append(shownPairs, p)
		}
	}
	for _, l := range links {
		shownPairs = append(shownPairs, [2]string{l.Before, l.After})
	}
	folded := dag.New(shownPairs, KeyLess)
	nodes := make([]protocol.FoldedNode, 0, len(keys))
	for _, key := range keys {
		nodes = append(nodes, protocol.FoldedNode{Key: key, Depth: folded.Depth(key)})
	}
	return protocol.FoldedGraph{Nodes: nodes, Links: links}
}

// exitedRef は終了したセッションの置き場のノードか。
func (g *builder) exitedRef(key string) bool {
	n := g.nodes[key]
	return n.Kind == KindRef && n.State == StateExited
}

// shownWhenFolded は完了したノードを隠した図に、終了の置き場でないノードを見せるか。完了したノードは隠すが、
// 下流に完了していないノードが無く、完了も終了もしていない上流を直接持つものは残す。peer に渡した作業の報告を受けて
// 完了にしたタスクがこれで、隠すと peer が線を持たずに浮く。上流が完了・終了したら隠す。
func (g *builder) shownWhenFolded(a *dag.Graph, key string) bool {
	if g.nodes[key].State != StateCompleted {
		return true
	}
	down, _ := a.Reach(key)
	for k := range down {
		if g.nodes[k].State != StateCompleted {
			return false
		}
	}
	for _, l := range g.links {
		if l.After != key {
			continue
		}
		if s := g.nodes[l.Before].State; s != StateCompleted && s != StateExited && s != StateExternal {
			return true
		}
	}
	return false
}

// exitedInUse は終了したセッションの置き場に、完了していない相手が完了を隠した図に残っているか (#455)。下流があれば
// 下流で、無ければ直接の上流で決める。相手が全部済むか隠れると線の無いカードになる。shown は完了を隠した図に見せる
// ノードで、終了の置き場を含まない。
func (g *builder) exitedInUse(a *dag.Graph, key string, shown map[string]bool) bool {
	pending := func(k string) bool { return shown[k] && g.nodes[k].State != StateCompleted }
	down, _ := a.Reach(key)
	for k := range down {
		if pending(k) {
			return true
		}
	}
	if len(down) > 0 {
		return false
	}
	for _, l := range g.links {
		if l.After == key && pending(l.Before) {
			return true
		}
	}
	return false
}

// rank は原因の鎖で先に選ぶ上流の順。止まっているもの、進行中のもの、それ以外。
func rank(state string) int {
	switch {
	case halted[state]:
		return 0
	case state == StateWorking:
		return 1
	default:
		return 2
	}
}

// mentionedMemos はタスクのノードの Key → description に id が書かれたメモ (status を問わない)。
func (g *builder) mentionedMemos() map[string][]MemoRef {
	out := map[string][]MemoRef{}
	for _, t := range g.in.Tasks {
		key := ref.Task(t.SessionID, t.ID)
		for _, m := range parking.Mentioned(g.in.Memos, t.Description) {
			out[key] = append(out[key], MemoRef{ID: m.ID, Title: m.Title, Status: m.Status})
		}
	}
	return out
}

// parked はノードのタスクの途中で置かれたメモの数。タスクを持たないノードは、タスクを指さずに
// そのセッションが置いたメモを数える。
func parked(n Node, memos []parking.Item) int {
	if n.SessionID == "" || n.Kind == KindTodo {
		return 0
	}
	return len(parking.PlacedDuring(memos, n.SessionID, n.TaskID))
}

// KeyLess は Key を比べる。同じセッションの task ID と TodoWrite の項目の番号は数字なので、"10" が "9" より後に
// なるように数で比べる。key を / で区切った列の辞書順にし、区切りどうしは segmentLess で比べる (sort に渡せる
// 厳密弱順序にする)。
func KeyLess(a, b string) bool {
	sa, sb := strings.Split(a, "/"), strings.Split(b, "/")
	for i := range min(len(sa), len(sb)) {
		if sa[i] == sb[i] {
			continue
		}
		return segmentLess(sa[i], sb[i])
	}
	return len(sa) < len(sb)
}

// segmentLess は数の区切りを数の順に先へ、数でない区切りを文字列の順に後へ置く。数が同じ区切り ("1" と "01") は
// 文字列で分ける。
func segmentLess(a, b string) bool {
	na, errA := strconv.Atoi(a)
	nb, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil && na != nb:
		return na < nb
	case (errA == nil) != (errB == nil):
		return errA == nil
	default:
		return a < b
	}
}
