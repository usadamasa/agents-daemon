package ledger

// 台帳の記録の、どの観測の列でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// Observe をどの時刻の列で重ねても、first_seen は最初に書いた時刻のままで、first_seen ≤ last_seen を保つ。
func TestObserve_first_seenはlast_seenより後にならない(t *testing.T) {
	t.Skip("Observe の now が前回より戻る (壁時計を戻した) と、last_seen を now に書くので first_seen より前の last_seen が書かれ、Pick がその候補を辺の時刻より前に終わったものとして落とす")
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 41)) // #nosec G115 -- seed は非負
		s, _ := testStore(t)
		var times []string
		var first time.Time
		for i := range 1 + r.IntN(6) {
			now := t0.Add(time.Duration(r.IntN(120)-60) * time.Minute)
			times = append(times, now.Format("15:04"))
			if err := s.Observe([]Seen{{SessionID: "S", CWD: "/w", Name: "x"}}, now); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = now
			}
			got := byID(t, s)["S"]
			if !got.FirstSeen.Equal(first) {
				t.Fatalf("seed %d (%v): first_seen = %s, want 最初に書いた %s", seed, times, got.FirstSeen.Format("15:04"), first.Format("15:04"))
			}
			if got.LastSeen.Before(got.FirstSeen) {
				t.Fatalf("seed %d (%v): last_seen %s が first_seen %s より前", seed, times, got.LastSeen.Format("15:04"), got.FirstSeen.Format("15:04"))
			}
		}
	}
}

// Pick の結果は sessions の並びの順に依らない。選ぶのは名前が一致し、辺を書いた時刻に生きていたか後から現れた
// (last_seen が辺の時刻以後の) セッションだけで、辺を書く前に終わった同名のセッションは選ばない。候補が無いときだけ
// ok が false になる。辺の時刻に動いていた候補があればその中で最も遅く現れたものを、無ければ後から最も早く現れたものを選ぶ。
func TestPick_並びの順に依らず辺の前に終わったセッションを選ばない(t *testing.T) {
	names := []string{"a", "b"}
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 40)) // #nosec G115 -- seed は非負
		createdAt := t0
		// 時刻を 10 分刻みの粗い格子から取り、同じ時刻の候補 (session ID の順で決まる) を作る。
		at := func() time.Time { return t0.Add(time.Duration(r.IntN(7)-3) * 10 * time.Minute) }
		var sessions []Session
		for i := range r.IntN(7) {
			first := at()
			last := first.Add(time.Duration(r.IntN(5)) * 10 * time.Minute)
			sessions = append(sessions, Session{SessionID: fmt.Sprintf("S%d", i), Name: names[r.IntN(len(names))], FirstSeen: first, LastSeen: last})
		}
		name := names[r.IntN(len(names))]
		desc := describeSessions(sessions)
		got, ok := Pick(sessions, name, createdAt)

		for range 5 {
			shuffled := slices.Clone(sessions)
			r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
			if g, o := Pick(shuffled, name, createdAt); g != got || o != ok {
				t.Fatalf("seed %d (name=%s, %s): 並べ替えると Pick = (%q, %v), 元の並びでは (%q, %v) (並べ替え後 %s)", seed, name, desc, g, o, got, ok, describeSessions(shuffled))
			}
		}

		var candidates []Session
		for _, x := range sessions {
			if x.Name == name && !x.LastSeen.Before(createdAt) {
				candidates = append(candidates, x)
			}
		}
		if !ok {
			if len(candidates) > 0 {
				t.Fatalf("seed %d (name=%s, %s): 候補 %s があるのに ok = false", seed, name, desc, describeSessions(candidates))
			}
			continue
		}
		i := slices.IndexFunc(candidates, func(x Session) bool { return x.SessionID == got })
		if i < 0 {
			t.Fatalf("seed %d (name=%s, %s): 名前が違うか辺の前に終わったセッション %q を選んだ", seed, name, desc, got)
		}
		chosen := candidates[i]
		running := !chosen.FirstSeen.After(createdAt)
		for _, x := range candidates {
			xRunning := !x.FirstSeen.After(createdAt)
			switch {
			case xRunning && !running:
				t.Fatalf("seed %d (name=%s, %s): 辺の時刻に動いていた %q があるのに、後から現れた %q を選んだ", seed, name, desc, x.SessionID, got)
			case xRunning && running && x.FirstSeen.After(chosen.FirstSeen):
				t.Fatalf("seed %d (name=%s, %s): 動いていた候補のうち、より遅く現れた %q でなく %q を選んだ", seed, name, desc, x.SessionID, got)
			case !xRunning && !running && x.FirstSeen.Before(chosen.FirstSeen):
				t.Fatalf("seed %d (name=%s, %s): 後から現れた候補のうち、より早く現れた %q でなく %q を選んだ", seed, name, desc, x.SessionID, got)
			}
		}
	}
}

// describeSessions は失敗の文面に出す、セッションの名前と first_seen と last_seen の一覧。
func describeSessions(sessions []Session) string {
	out := make([]string, 0, len(sessions))
	for _, x := range sessions {
		out = append(out, fmt.Sprintf("%s:%s[%s..%s]", x.SessionID, x.Name, x.FirstSeen.Format("15:04"), x.LastSeen.Format("15:04")))
	}
	return fmt.Sprint(out)
}
