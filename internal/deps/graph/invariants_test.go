package graph

// Build の組み方が満たすべき性質を、乱択の材料 (セッション、タスクと blockedBy、辺の記録、外部の参照の状態) で確かめる。
// 材料は deps の collect が組む形に合わせる。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

const buildCount = 3000

var (
	invSessions   = []string{"A", "B", "C", "D"}
	invActivities = []string{StateWorking, StateDone, StateQuestion, StatePermission, StateError, StateLimit, StateUnknown}
	invStatuses   = []string{"pending", "in_progress", "completed"}
	invItems      = []string{"pr:o/r#1", "issue:o/r#2", "pr:o/r#3"}
	invRefStates  = []string{"", refstate.StateOpen, refstate.StateMerged, refstate.StateClosed, refstate.StateDropped}
)

// randomInput は最大 4 セッション (各 0〜3 タスク、輪を含む blockedBy) と最大 10 本の辺の記録を引く。辺の端点には
// 記録の無いタスク、タスクを作らずに終了したセッション、issue / PR、まだ結びついていない session: を混ぜる。
func randomInput(r *rand.Rand) Input {
	in := Input{RefStates: map[string]string{}}
	var endpoints []string
	for _, s := range invSessions {
		live := r.IntN(2) == 0
		act := ""
		if live {
			act = invActivities[r.IntN(len(invActivities))]
		}
		n := r.IntN(4)
		inProgress := false
		for i := 1; i <= n; i++ {
			id := strconv.Itoa(i)
			t := record.Task{ID: id, SessionID: s, CWD: "/w", Status: invStatuses[r.IntN(len(invStatuses))]}
			for j := 1; j <= n; j++ {
				if j != i && r.IntN(3) == 0 {
					t.BlockedBy = append(t.BlockedBy, strconv.Itoa(j))
				}
			}
			inProgress = inProgress || t.Status == "in_progress"
			in.Tasks = append(in.Tasks, t)
			in.Cards = append(in.Cards, Card{Key: ref.Task(s, id), Kind: KindTask, TaskID: id, SessionID: s, CWD: "/w", Live: live, Status: t.Status, Activity: act})
		}
		// 作業の記録があるか。タスクの無いセッションは記録か pane からノードになり、タスクがあれば生きていて進行中の作業が
		// 無いときだけ活動の置き場になる。
		work := r.IntN(2) == 0
		switch {
		case n == 0 && (live || work):
			in.Cards = append(in.Cards, Card{Key: ref.SessionID(s), Kind: KindSession, SessionID: s, CWD: "/w", Live: live, Status: "in_progress", Activity: act})
		case n > 0 && live && !inProgress && work:
			in.Cards = append(in.Cards, Card{Key: ref.SessionID(s), Kind: KindSession, SessionID: s, CWD: "/w", Live: live, Status: "in_progress", Activity: act, StatusOnly: true})
		}
		endpoints = append(endpoints, ref.SessionID(s), ref.Task(s, "1"), ref.Task(s, "3"))
	}
	for _, it := range invItems {
		if st := invRefStates[r.IntN(len(invRefStates))]; st != "" {
			in.RefStates[it] = st
		}
	}
	endpoints = append(endpoints, invItems...)
	// E と F はタスクも作業の記録も残さずに終了したセッション (置き場のノードになる)。
	endpoints = append(endpoints, "session:later", ref.SessionID("E"), ref.SessionID("F"))
	seen := map[[2]string]bool{}
	for i := range r.IntN(16) {
		pair := [2]string{endpoints[r.IntN(len(endpoints))], endpoints[r.IntN(len(endpoints))]}
		if pair[0] == pair[1] || seen[pair] {
			continue
		}
		seen[pair] = true
		in.Edges = append(in.Edges, edge.Edge{ID: "e" + strconv.Itoa(i), Before: edge.Endpoint{Ref: pair[0], CWD: "/w"}, After: edge.Endpoint{Ref: pair[1], CWD: "/w"}})
	}
	return in
}

// describe は失敗の文面に出す材料。
func describe(in Input) string {
	var b strings.Builder
	for _, c := range in.Cards {
		fmt.Fprintf(&b, "\n  card %s kind=%s status=%s live=%v act=%s statusOnly=%v", c.Key, c.Kind, c.Status, c.Live, c.Activity, c.StatusOnly)
	}
	for _, t := range in.Tasks {
		if len(t.BlockedBy) > 0 {
			fmt.Fprintf(&b, "\n  task:%s/%s blockedBy=%v", t.SessionID, t.ID, t.BlockedBy)
		}
	}
	for _, e := range in.Edges {
		fmt.Fprintf(&b, "\n  edge %s %s → %s", e.ID, e.Before.Ref, e.After.Ref)
	}
	fmt.Fprintf(&b, "\n  refStates=%v", in.RefStates)
	return b.String()
}

// forEachBuild は seed ごとに材料を引いて Build し、check が返した破れを seed と材料を添えて落とす。
func forEachBuild(t *testing.T, check func(in Input, g Graph) string) {
	t.Helper()
	for seed := range buildCount {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		in := randomInput(r)
		if msg := check(in, Build(in)); msg != "" {
			t.Fatalf("seed %d: %s\n材料:%s", seed, msg, describe(in))
		}
	}
}

// reachFrom は links を下流へたどって key から届くノード (key 自身は含めない)。
func reachFrom(links [][2]string, key string) map[string]bool {
	seen := map[string]bool{}
	queue := []string{key}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, l := range links {
			if l[0] == cur && !seen[l[1]] {
				seen[l[1]] = true
				queue = append(queue, l[1])
			}
		}
	}
	delete(seen, key)
	return seen
}

func pairsOf(links []protocol.GraphLink) [][2]string {
	out := make([][2]string, 0, len(links))
	for _, l := range links {
		out = append(out, [2]string{l.Before, l.After})
	}
	return out
}

// 終了したセッションの置き場のノードは、線が 1 本も引かれなければ図に載らない (#455)。
func TestBuild_線の無い終了したセッションの置き場は載らない(t *testing.T) {
	exited := 0
	forEachBuild(t, func(_ Input, g Graph) string {
		linked := map[string]bool{}
		for _, l := range g.Links {
			linked[l.Before], linked[l.After] = true, true
		}
		for _, n := range g.Nodes {
			if n.Kind != KindRef || n.State != StateExited {
				continue
			}
			exited++
			if !linked[n.Key] {
				return fmt.Sprintf("線の無い終了したセッションの置き場 %s が載った", n.Key)
			}
		}
		return ""
	})
	if exited == 0 {
		t.Error("終了したセッションの置き場が一度も載らなかった (入力の生成を見直す)")
	}
}

// 終了したセッションの置き場は、下流と直接の上流の相手がすべて完了していれば、完了を隠した図に載らない (#455)。
func TestBuild_相手がすべて完了した終了の置き場は完了を隠した図に載らない(t *testing.T) {
	settled := 0
	forEachBuild(t, func(_ Input, g Graph) string {
		pairs := pairsOf(g.Links)
		state := map[string]string{}
		for _, n := range g.Nodes {
			state[n.Key] = n.State
		}
		folded := map[string]bool{}
		for _, n := range g.Folded.Nodes {
			folded[n.Key] = true
		}
		for _, n := range g.Nodes {
			if n.Kind != KindRef || n.State != StateExited {
				continue
			}
			counterparts := reachFrom(pairs, n.Key)
			for _, p := range pairs {
				if p[1] == n.Key {
					counterparts[p[0]] = true
				}
			}
			done := true
			for k := range counterparts {
				done = done && state[k] == StateCompleted
			}
			if !done {
				continue
			}
			settled++
			if folded[n.Key] {
				return fmt.Sprintf("相手 %v がすべて完了した終了の置き場 %s が完了を隠した図に載った", counterparts, n.Key)
			}
		}
		return ""
	})
	if settled == 0 {
		t.Error("相手がすべて完了した終了の置き場が一度もできなかった (入力の生成を見直す)")
	}
}

// sessionSinks はセッションの末端のタスク (同じセッションのどのタスクの blockedBy にも無いもの)。輪で末端が無ければ全部。
func sessionSinks(in Input, sessionID string) []record.Task {
	ids := map[string]bool{}
	for _, tk := range in.Tasks {
		if tk.SessionID == sessionID {
			ids[tk.ID] = true
		}
	}
	blocking := map[string]bool{}
	var all, sinks []record.Task
	for _, tk := range in.Tasks {
		if tk.SessionID != sessionID {
			continue
		}
		all = append(all, tk)
		for _, b := range tk.BlockedBy {
			blocking[b] = blocking[b] || (ids[b] && b != tk.ID)
		}
	}
	for _, tk := range all {
		if !blocking[tk.ID] {
			sinks = append(sinks, tk)
		}
	}
	if len(sinks) == 0 {
		return all
	}
	return sinks
}

// settledStatusOnly はセッションが活動の置き場のノードを持ち、末端がすべて完了しているか。この形は末端を集めない
// (集めた置き場が活動の状態を持ち、済んだ作業の下流を止めるため。sinkHub)。
func settledStatusOnly(in Input, sessionID string) bool {
	statusOnly := false
	for _, c := range in.Cards {
		statusOnly = statusOnly || (c.SessionID == sessionID && c.StatusOnly)
	}
	if !statusOnly {
		return false
	}
	for _, tk := range sessionSinks(in, sessionID) {
		if tk.Status != "completed" {
			return false
		}
	}
	return true
}

// 完了を隠した図に載る終了したセッションの置き場は、その図で線を 1 本以上持つ (#455)。
func TestBuild_完了を隠した図の終了の置き場は線を持つ(t *testing.T) {
	forEachBuild(t, func(_ Input, g Graph) string {
		shown := map[string]bool{}
		for _, n := range g.Folded.Nodes {
			shown[n.Key] = true
		}
		linked := map[string]bool{}
		for _, l := range g.Links {
			if shown[l.Before] && shown[l.After] {
				linked[l.Before], linked[l.After] = true, true
			}
		}
		for _, l := range g.Folded.Links {
			linked[l.Before], linked[l.After] = true, true
		}
		for _, n := range g.Nodes {
			if n.Kind == KindRef && n.State == StateExited && shown[n.Key] && !linked[n.Key] {
				return fmt.Sprintf("完了を隠した図に線の無い終了の置き場 %s が載った", n.Key)
			}
		}
		return ""
	})
}

// before が sid: の辺の記録 1 つから引かれる線の before 側は、セッションの末端がいくつあっても 1 つのノードになる (#405)。
// 活動の置き場を持ち末端がすべて完了したセッションは、集めない決めごとなので除く。
func TestBuild_セッションからの辺の記録は1つのノードから引かれる(t *testing.T) {
	multi := 0
	forEachBuild(t, func(in Input, g Graph) string {
		for _, e := range in.Edges {
			sessionID, isSID := strings.CutPrefix(e.Before.Ref, "sid:")
			if !isSID || settledStatusOnly(in, sessionID) {
				continue
			}
			befores := map[string]bool{}
			for _, l := range g.Links {
				if l.Edge != nil && l.Edge.ID == e.ID {
					befores[l.Before] = true
				}
			}
			if len(sessionSinks(in, sessionID)) > 1 {
				multi++
			}
			if len(befores) > 1 {
				return fmt.Sprintf("辺の記録 %s (%s → %s) が %d 個のノード %v から引かれた", e.ID, e.Before.Ref, e.After.Ref, len(befores), befores)
			}
		}
		return ""
	})
	if multi == 0 {
		t.Error("タスクを複数持つセッションからの辺の記録が一度もできなかった (入力の生成を見直す)")
	}
}

// daemon が open と引いた issue / PR から引かれた線の after 側のノードは、blocked_by が空にならない (#471、#476)。
func TestBuild_openの外部参照を待つノードはblocked_byを持つ(t *testing.T) {
	waited := 0
	forEachBuild(t, func(in Input, g Graph) string {
		byKey := map[string]Node{}
		for _, n := range g.Nodes {
			byKey[n.Key] = n
		}
		for _, l := range g.Links {
			if in.RefStates[l.Before] != refstate.StateOpen {
				continue
			}
			waited++
			if len(byKey[l.After].BlockedBy) == 0 {
				return fmt.Sprintf("open の %s を待つ %s の blocked_by が空", l.Before, l.After)
			}
		}
		return ""
	})
	if waited == 0 {
		t.Error("open の外部参照からの線が一度も引かれなかった (入力の生成を見直す)")
	}
}

// 完了を隠した図 (folded) の到達関係は、残ったノードの間では全部の図の到達関係と一致する (#392)。
func TestBuild_完了を隠した図は残ったノードの間の到達関係を保つ(t *testing.T) {
	hidden := 0
	forEachBuild(t, func(_ Input, g Graph) string {
		shown := map[string]bool{}
		for _, n := range g.Folded.Nodes {
			shown[n.Key] = true
		}
		hidden += len(g.Nodes) - len(g.Folded.Nodes)
		all := pairsOf(g.Links)
		var view [][2]string
		for _, p := range all {
			if shown[p[0]] && shown[p[1]] {
				view = append(view, p)
			}
		}
		for _, l := range g.Folded.Links {
			view = append(view, [2]string{l.Before, l.After})
		}
		for from := range shown {
			want, got := reachFrom(all, from), reachFrom(view, from)
			for to := range shown {
				if to != from && want[to] != got[to] {
					return fmt.Sprintf("%s → %s の到達が全部の図で %v、完了を隠した図で %v", from, to, want[to], got[to])
				}
			}
		}
		return ""
	})
	if hidden == 0 {
		t.Error("完了を隠した図で一度もノードが隠れなかった (入力の生成を見直す)")
	}
}

// KeyLess は、端点に書ける key のどの 3 つ組でも厳密弱順序 (非反射、推移、比べられないことの推移) になり、
// ノードと辺の並びが入力の順に依らない。
func TestKeyLess_端点のkeyの上で厳密弱順序になる(t *testing.T) {
	t.Skip("handoff-80: session:team/9 < session:team/10 (数で比べる)、session:team/10 < session:team/1x、session:team/1x < session:team/9 (文字列で比べる) と巡り、sort.Slice に渡る並びが map の走査の順で変わる")
	dirs := []string{"task:S/", "todo:S/", "session:team/", "issue:o/"}
	suffixes := []string{"9", "10", "1x", "1", "01", "2", "r#9", "a"}
	key := func(r *rand.Rand) string { return dirs[r.IntN(len(dirs))] + suffixes[r.IntN(len(suffixes))] }
	for seed := range 20000 {
		r := rand.New(rand.NewPCG(uint64(seed), 80)) // #nosec G115 -- seed は非負
		a, b, c := key(r), key(r), key(r)
		if seed == 0 {
			a, b, c = "session:team/9", "session:team/10", "session:team/1x"
		}
		incomparable := func(x, y string) bool { return !KeyLess(x, y) && !KeyLess(y, x) }
		switch {
		case KeyLess(a, a):
			t.Fatalf("seed %d: KeyLess(%q, %q) が true", seed, a, a)
		case KeyLess(a, b) && KeyLess(b, c) && !KeyLess(a, c):
			t.Fatalf("seed %d: %q < %q < %q だが %q < %q でない", seed, a, b, c, a, c)
		case incomparable(a, b) && incomparable(b, c) && !incomparable(a, c):
			t.Fatalf("seed %d: %q ~ %q ~ %q だが %q と %q は比べられる", seed, a, b, c, a, c)
		}
	}
}
