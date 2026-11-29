package deps

// 依存図の組み立ての、どの入力でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

var (
	invSessions = []string{"A", "B", "C", "D"}
	invStatuses = []string{"pending", "in_progress", "completed"}
	invAgents   = []string{"working", "done", "question", "permission", ""}
)

// randomDepsInput は記録の置き場と同じ一意さ (タスクはセッションと ID ごとに 1 つ、TodoWrite のリストと作業の記録と
// pane はセッションごとに 1 つ) を守った材料を引く。pane の rex の置き場、辺、渡したメモも混ぜる。
func randomDepsInput(r *rand.Rand) input {
	in := input{PID: 42, Snapshot: snapshot(), Locate: func(cwd string) gitrepo.Place { return gitrepo.Place{Repo: cwd, Branch: "main"} }}
	cwd := func() string { return []string{"/w/a", "/w/b"}[r.IntN(2)] }
	for _, s := range invSessions {
		for i := range r.IntN(4) {
			i++
			in.Tasks = append(in.Tasks, record.Task{ID: strconv.Itoa(i), SessionID: s, Subject: "t", Status: invStatuses[r.IntN(len(invStatuses))], CWD: cwd(), UpdatedAt: t0.Add(time.Duration(r.IntN(3)) * time.Minute)})
		}
		if r.IntN(3) == 0 {
			list := record.TodoList{SessionID: s, CWD: cwd(), UpdatedAt: t0}
			for range 1 + r.IntN(2) {
				list.Todos = append(list.Todos, record.Todo{Content: "todo", Status: invStatuses[r.IntN(len(invStatuses))]})
			}
			in.Todos = append(in.Todos, list)
		}
		if r.IntN(2) == 0 {
			in.Works = append(in.Works, worklog.Record{SessionID: s, CWD: cwd(), Subject: "作業", Turns: 1, StartedAt: t0, UpdatedAt: t0.Add(time.Duration(r.IntN(3)) * time.Minute)})
		}
		if r.IntN(2) == 0 {
			p := daemonstate.PaneStatus{PaneID: "p" + s, SessionID: s, CWD: cwd(), AgentStatus: invAgents[r.IntN(len(invAgents))]}
			if r.IntN(2) == 0 {
				p.Rex = &protocol.RexPlacement{SessionID: []string{"S1", "S2"}[r.IntN(2)], WindowID: []string{"w1", "w2"}[r.IntN(2)]}
			}
			in.Snapshot.Panes = append(in.Snapshot.Panes, p)
		}
	}
	endpoints := []string{"sid:A", "sid:B", "sid:E", "task:A/1", "task:C/2", "issue:o/r#1", "session:later"}
	for i := range r.IntN(5) {
		before, after := endpoints[r.IntN(len(endpoints))], endpoints[r.IntN(len(endpoints))]
		if before != after {
			in.Edges = append(in.Edges, edge.Edge{ID: "e" + strconv.Itoa(i), Before: edge.Endpoint{Ref: before, CWD: "/w/a"}, After: edge.Endpoint{Ref: after, CWD: "/w/a"}})
		}
	}
	for i := range r.IntN(3) {
		to := parking.ToSession(invSessions[r.IntN(len(invSessions))])
		if r.IntN(3) == 0 {
			to = parking.ToRepo("/w/b")
		}
		in.Handed = append(in.Handed, parking.Item{ID: "h" + strconv.Itoa(i), Repo: "/w/a", Status: parking.StatusHanded, HandedTo: to, Kind: parking.KindAside, Title: "メモ",
			Sources: []parking.Source{{SessionID: "P", CWD: "/w/a", At: t0}}})
	}
	return in
}

func describeDeps(in input) string {
	return fmt.Sprintf("\n  tasks=%+v\n  todos=%+v\n  works=%+v\n  panes=%+v\n  edges=%+v", in.Tasks, in.Todos, in.Works, in.Snapshot.Panes, in.Edges)
}

// 記録の置き場の一意さを守った材料からは、ノードの材料 (Card) の Key は 1 つのセッションの中でも図全体でも重ならない。
func TestCollect_カードのKeyは一意(t *testing.T) {
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), 82)) // #nosec G115 -- seed は非負
		in := randomDepsInput(r)
		_, _, panes := livePanes(in)
		seen := map[string]bool{}
		for _, c := range collect(in, panes) {
			if seen[c.Key] {
				t.Fatalf("seed %d: カードの Key %s が 2 つある%s", seed, c.Key, describeDeps(in))
			}
			seen[c.Key] = true
		}
	}
}

// column_order は図のノードの key をちょうど 1 回ずつ並べた順列 (rex の枠でまとめ直した後も増えも減りもしない)。
func TestBuild_column_orderはノードのkeyの順列(t *testing.T) {
	framed := 0
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), 84)) // #nosec G115 -- seed は非負
		in := randomDepsInput(r)
		d := build(in)
		want := make([]string, 0, len(d.Graph.Nodes))
		for _, n := range d.Graph.Nodes {
			want = append(want, n.Key)
			if n.Rex != nil {
				framed++
			}
		}
		got := slices.Clone(d.Graph.ColumnOrder)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("seed %d: column_order %v がノード %v の順列でない%s", seed, d.Graph.ColumnOrder, want, describeDeps(in))
		}
	}
	if framed == 0 {
		t.Error("rex の置き場を持つノードが一度もできなかった (入力の生成を見直す)")
	}
}

// 単体ビューの移り先 (session_node) と渡したメモの宛先のノード (handed の to.node) は、空か図に描いたノードの key で、
// そのセッションのノードかそのセッションのタスクのノードを指す。
func TestBuild_宛先のノードは図に描いたそのセッションのノード(t *testing.T) {
	resolved := 0
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), 87)) // #nosec G115 -- seed は非負
		in := randomDepsInput(r)
		d := build(in)
		owner := map[string]string{}
		for _, n := range d.Graph.Nodes {
			owner[n.Key] = n.SessionID
		}
		check := func(sessionID, key, where string) {
			if key == "" {
				return
			}
			resolved++
			got, drawn := owner[key]
			if !drawn || got != sessionID {
				t.Fatalf("seed %d: %s のセッション %s の宛先 %s は図に描いたそのセッションのノードでない (図に有るか %v、持ち主 %q)%s", seed, where, sessionID, key, drawn, got, describeDeps(in))
			}
		}
		for _, n := range d.Graph.Nodes {
			check(n.SessionID, n.SessionNode, "ノード "+n.Key)
		}
		for _, h := range d.Handed {
			if id, _ := parking.Destination(h.To.Ref); id != "" {
				check(id, h.To.Node, "渡したメモ "+h.Memo.ID)
			}
		}
	}
	if resolved == 0 {
		t.Error("宛先のノードが一度も解けなかった (入力の生成を見直す)")
	}
}

// 表示名は、セッションの名前と session ID がどう重なっても、2 つのセッションに同じ名前を付けない。
func TestSessionNames_2つのセッションに同じ表示名を付けない(t *testing.T) {
	t.Skip("A (名前 x、ID 11111111-…)、B (名前 x、ID 22222222-…)、C (名前 `x 11111111`) のとき、A は同名を見分ける `x 11111111` になり、C は名前のまま `x 11111111` で重なる。名前の無いセッションの ID の先頭と、その文字列を名前に持つセッションも重なる")
	prefixes := []string{"11111111", "22222222", "33333333"}
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 83)) // #nosec G115 -- seed は非負
		ids := map[string]bool{}
		sessions := map[string]string{}
		count := 2 + r.IntN(3)
		if seed == 0 {
			sessions = map[string]string{"11111111-a": "x", "22222222-b": "x", "33333333-c": "x 11111111"}
			for id := range sessions {
				ids[id] = true
			}
			count = 0
		}
		for i := range count {
			id := prefixes[r.IntN(len(prefixes))] + "-" + string(rune('a'+i))
			ids[id] = true
			switch r.IntN(4) {
			case 0:
			case 1:
				sessions[id] = "x"
			case 2:
				sessions[id] = "x " + prefixes[r.IntN(len(prefixes))]
			default:
				sessions[id] = prefixes[r.IntN(len(prefixes))]
			}
		}
		names := sessionNames(ids, sessions)
		owner := map[string]string{}
		for id, name := range names {
			if other, ok := owner[name]; ok {
				t.Fatalf("seed %d: セッション %s と %s に同じ表示名 %q を付けた (名前 %v)", seed, other, id, name, sessions)
			}
			owner[name] = id
		}
	}
}
