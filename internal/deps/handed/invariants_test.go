package handed

// 宛先の解き方の、どの材料でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
)

// Node は図に描いたセッションのノードか、図に描いたそのセッションの作業のうち進行中、未着手、完了の順で先のものを返し、
// 候補が無いときだけ空を返す。
func TestResolver_Node_返すのは図に描いたそのセッションのノードか空(t *testing.T) {
	sessions := []string{"A", "B"}
	statuses := []string{"pending", "in_progress", "completed"}
	order := map[string]int{"in_progress": 0, "pending": 1, "completed": 2}
	undrawn := 0
	defer func() {
		if undrawn == 0 {
			t.Errorf("図に描かないカードが一度も候補に混ざらなかった (入力の生成を見直す)")
		}
	}()
	for seed := range 3000 {
		r := rand.New(rand.NewPCG(uint64(seed), 87)) // #nosec G115 -- seed は非負
		var cards []graph.Card
		var nodes []protocol.GraphNode
		drawn := map[string]bool{}
		for _, s := range sessions {
			if r.IntN(3) == 0 {
				cards = append(cards, graph.Card{Key: ref.SessionID(s), Kind: graph.KindSession, SessionID: s, Status: "in_progress"})
			}
			for i := range r.IntN(4) {
				c := graph.Card{Key: ref.Task(s, strconv.Itoa(i+1)), Kind: graph.KindTask, SessionID: s, Status: statuses[r.IntN(len(statuses))]}
				if r.IntN(2) == 0 {
					c.Key, c.Kind = ref.Todo(s, i), graph.KindTodo
				}
				cards = append(cards, c)
			}
		}
		for _, c := range cards {
			if r.IntN(3) == 0 {
				continue
			}
			nodes = append(nodes, protocol.GraphNode{Key: c.Key, SessionID: c.SessionID})
			drawn[c.Key] = true
		}
		res := NewResolver(cards, nodes, nil, nil)
		for _, s := range sessions {
			got := res.Node(s)
			best := -1
			for _, c := range cards {
				if c.SessionID != s || c.Kind == graph.KindSession {
					continue
				}
				if !drawn[c.Key] {
					undrawn++
					continue
				}
				if best < 0 || order[c.Status] < best {
					best = order[c.Status]
				}
			}
			var gotCard *graph.Card
			for i := range cards {
				if cards[i].Key == got {
					gotCard = &cards[i]
				}
			}
			switch {
			case drawn[ref.SessionID(s)]:
				if got != ref.SessionID(s) {
					t.Fatalf("seed %d: セッション %s のノードが図にあるのに %q を返した\n  cards %+v\n  drawn %v", seed, s, got, cards, drawn)
				}
			case got == "":
				if best >= 0 {
					t.Fatalf("seed %d: セッション %s の図に描いた候補があるのに空を返した\n  cards %+v\n  drawn %v", seed, s, cards, drawn)
				}
			case !drawn[got] || gotCard == nil || gotCard.SessionID != s:
				t.Fatalf("seed %d: セッション %s に図に描いたそのセッションのノードでない %q を返した\n  cards %+v\n  drawn %v", seed, s, got, cards, drawn)
			case order[gotCard.Status] != best:
				t.Fatalf("seed %d: セッション %s に %s (%s) を返したが、より先に選ぶ候補がある\n  cards %+v\n  drawn %v", seed, s, got, gotCard.Status, cards, drawn)
			}
		}
	}
}
