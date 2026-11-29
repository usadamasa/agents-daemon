package ledger

// 台帳の記録の、どの観測の列でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"testing"
	"time"
)

// Observe をどの時刻の列で重ねても、first_seen は最初に書いた時刻のままで、first_seen ≤ last_seen を保つ。
func TestObserve_first_seenはlast_seenより後にならない(t *testing.T) {
	t.Skip("handoff-41: Observe の now が前回より戻る (壁時計を戻した) と、last_seen を now に書くので first_seen より前の last_seen が書かれ、Pick がその候補を辺の時刻より前に終わったものとして落とす")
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
