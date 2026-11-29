package refpoll

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/mention"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
)

// propRefs は乱択の辺の端点の候補。引く issue / PR のほかに、引かない種類の参照を混ぜる。
var propRefs = []string{
	"pr:o/r#1", "pr:o/r#2", "issue:o/r#3", "issue:o/r#4", "pr:a/b#5", "issue:a/b#6",
	"sid:s1", "session:n", "task:s1/1",
}

// propMentions は乱択の言及の候補。鍵 (o/r#1 の形) は辺の端点の参照とは別の綴りになる。
var propMentions = []mention.Mention{{Repo: "o/r", Number: 1}, {Repo: "o/r", Number: 3}, {Repo: "a/b", Number: 7}}

var propStates = []string{refstate.StateOpen, refstate.StateMerged, refstate.StateClosed, refstate.StateDropped}

// dueInput は due に渡す材料と、呼ぶ前の失敗の記録。
type dueInput struct {
	edges    []edge.Edge
	mentions []mention.Mention
	cached   map[string]refstate.Record
	failures map[string]failure
	now      time.Time
}

// randomDueInput は辺、言及、写し、失敗の記録を乱択で作る。写しの CheckedAt は分の単位にして同じ時刻を作り、
// 参照の順で並べる場面を混ぜる。失敗の記録は辺にも言及にも無い鍵を含む。
func randomDueInput(r *rand.Rand) dueInput {
	now := t0.Add(10 * refstate.RefreshInterval)
	in := dueInput{cached: map[string]refstate.Record{}, failures: map[string]failure{}, now: now}
	for range r.IntN(6) {
		in.edges = append(in.edges, edge.Edge{
			Before: edge.Endpoint{Ref: propRefs[r.IntN(len(propRefs))]},
			After:  edge.Endpoint{Ref: propRefs[r.IntN(len(propRefs))]},
		})
	}
	for _, m := range propMentions {
		if r.IntN(2) == 0 {
			in.mentions = append(in.mentions, m)
		}
	}
	for _, key := range propRefs {
		if _, ok := ref.ParseItem(key); !ok || r.IntN(3) == 0 {
			continue
		}
		in.cached[key] = refstate.Record{
			Ref: key, State: propStates[r.IntN(len(propStates))],
			CheckedAt: now.Add(-time.Duration(r.IntN(12)) * time.Minute),
		}
	}
	keys := append(slices.Clone(propRefs), "o/r#1", "o/r#3", "a/b#7", "pr:gone/x#9", "gone/x#9")
	for _, key := range keys {
		if r.IntN(3) == 0 {
			in.failures[key] = failure{retryAt: now.Add(time.Duration(r.IntN(7)-3) * time.Minute), reason: "r-" + key}
		}
	}
	return in
}

// eligible は辺の端点のうち、引く時期が来ているもの (写しが無いか open で間隔が過ぎ、失敗の後の間隔も過ぎた
// issue / PR)。
func eligible(edges []edge.Edge, cached map[string]refstate.Record, failures map[string]failure, now time.Time) map[string]bool {
	out := map[string]bool{}
	for _, e := range edges {
		for _, ep := range []string{e.Before.Ref, e.After.Ref} {
			if _, ok := ref.ParseItem(ep); !ok {
				continue
			}
			rec, found := cached[ep]
			f, failed := failures[ep]
			if refstate.Due(rec, found, now) && (!failed || !now.Before(f.retryAt)) {
				out[ep] = true
			}
		}
	}
	return out
}

// precedes は引く順で a が b より先に来てよいか。写しの無い参照が先、次に CheckedAt の古い順、同じなら参照の順。
func precedes(a, b string, cached map[string]refstate.Record) bool {
	ra, fa := cached[a]
	rb, fb := cached[b]
	switch {
	case fa != fb:
		return !fa
	case fa && !ra.CheckedAt.Equal(rb.CheckedAt):
		return ra.CheckedAt.Before(rb.CheckedAt)
	}
	return a < b
}

// due が返すのは、辺の端点の issue / PR のうち引く時期が来ているものちょうどで、重複が無く、写しの無い参照、
// CheckedAt の古い順、参照の順に並ぶ。呼んだ後の失敗の記録は、辺の端点の issue / PR か言及の鍵のものだけが
// 元の値のまま残る。
func TestDue_引く順と失敗の記録の掃除(t *testing.T) {
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 70))
		in := randomDueInput(r)
		before := map[string]failure{}
		for k, v := range in.failures {
			before[k] = v
		}
		p := &Poller{failures: in.failures}
		got := p.due(in.edges, in.mentions, in.cached, in.now)

		want := eligible(in.edges, in.cached, before, in.now)
		seen := map[string]bool{}
		for _, k := range got {
			if seen[k] {
				t.Fatalf("seed %d: due = %v に %s が 2 回ある", seed, got, k)
			}
			seen[k] = true
		}
		if len(seen) != len(want) {
			t.Fatalf("seed %d: due = %v, want 集合 %v (edges %+v, cached %+v, failures %+v)", seed, got, want, in.edges, in.cached, before)
		}
		for k := range want {
			if !seen[k] {
				t.Fatalf("seed %d: due = %v に引く時期の %s が無い", seed, got, k)
			}
		}
		for i := 1; i < len(got); i++ {
			if !precedes(got[i-1], got[i], in.cached) {
				t.Fatalf("seed %d: due = %v で %s が %s より先 (cached %+v)", seed, got, got[i-1], got[i], in.cached)
			}
		}

		keep := map[string]bool{}
		for _, e := range in.edges {
			for _, ep := range []string{e.Before.Ref, e.After.Ref} {
				if _, ok := ref.ParseItem(ep); ok {
					keep[ep] = true
				}
			}
		}
		for _, m := range in.mentions {
			keep[m.Key()] = true
		}
		for k, v := range before {
			after, ok := p.failures[k]
			if keep[k] != ok {
				t.Fatalf("seed %d: 失敗の記録 %s が残る = %v, want %v (edges %+v, mentions %v)", seed, k, ok, keep[k], in.edges, in.mentions)
			}
			if ok && after != v {
				t.Fatalf("seed %d: 失敗の記録 %s が %+v から %+v に変わった", seed, k, v, after)
			}
		}
		if len(p.failures) > len(before) {
			t.Fatalf("seed %d: 失敗の記録が増えた: %+v", seed, p.failures)
		}
	}
}

// Refresh は 1 回に gh を高々 1 回呼び、引く時期の辺の端点があればそのうち引く順で先頭のものを引く。引く時期の
// 端点が無ければ (言及は渡していない) 呼ばない。gh の失敗と時刻の進みを乱択で混ぜる。
func TestRefresh_1回に引くのは引く順の先頭の1つ(t *testing.T) {
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, 71))
		remote := &fakeRemote{states: map[string]string{}, errs: map[string]error{}}
		for _, key := range propRefs {
			remote.states[key] = propStates[r.IntN(len(propStates))]
			if r.IntN(4) == 0 {
				remote.errs[key] = errors.New("gh が失敗")
			}
		}
		f, _ := newFixture(t, remote)
		for range 1 + r.IntN(5) {
			b, a := propRefs[r.IntN(len(propRefs))], propRefs[r.IntN(len(propRefs))]
			// 自分自身への辺のように書けない組は捨てる。
			_, _ = f.edges.Add(edge.Endpoint{Ref: b, CWD: "/w"}, edge.Endpoint{Ref: a, CWD: "/w"}, "", t0)
		}
		now := t0
		for step := range 25 {
			now = now.Add(time.Duration(r.IntN(4)) * time.Minute)
			if r.IntN(5) == 0 {
				key := propRefs[r.IntN(len(propRefs))]
				if remote.errs[key] == nil {
					remote.errs[key] = errors.New("gh が失敗")
				} else {
					delete(remote.errs, key)
				}
			}
			edges, err := f.edges.Find("", "")
			if err != nil {
				t.Fatal(err)
			}
			cached, err := f.refs.List()
			if err != nil {
				t.Fatal(err)
			}
			failures := map[string]failure{}
			for k, v := range f.p.failures {
				failures[k] = v
			}
			want := eligible(edges, cached, failures, now)

			calls := len(remote.calls)
			f.p.Refresh(context.Background(), now)
			made := remote.calls[calls:]
			if len(made) > 1 {
				t.Fatalf("seed %d step %d: 1 回の Refresh で %v を引いた", seed, step, made)
			}
			if len(want) == 0 {
				if len(made) != 0 {
					t.Fatalf("seed %d step %d: 引く時期の端点が無いのに %v を引いた", seed, step, made)
				}
				continue
			}
			if len(made) != 1 {
				t.Fatalf("seed %d step %d: 引く時期の端点 %v があるのに引かない", seed, step, want)
			}
			if !want[made[0]] {
				t.Fatalf("seed %d step %d: 引く時期でない %s を引いた (引く時期 %v)", seed, step, made[0], want)
			}
			for k := range want {
				if k != made[0] && precedes(k, made[0], cached) {
					t.Fatalf("seed %d step %d: %s より先に引く %s がある (cached %+v)", seed, step, made[0], k, cached)
				}
			}
		}
	}
}
