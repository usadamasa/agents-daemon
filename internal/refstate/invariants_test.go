package refstate

// 引き直しの判定の、どの時刻の組でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"testing"
	"time"
)

// open の写しは、記録の checked_at がいつであっても、今から RefreshInterval までのどこかで引き直す時期になる。
// 今の時点か RefreshInterval 後のどちらかで Due が true になればよい (今の直後の checked_at は間引くのが仕様)。
func TestDue_openの写しは今からRefreshInterval以内に引き直す(t *testing.T) {
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 65)) // #nosec G115 -- seed は非負
		checked := t0.Add(time.Duration(r.IntN(240)-120) * time.Minute)
		rec := Record{Ref: "pr:o/r#1", State: StateOpen, CheckedAt: checked}
		if !Due(rec, true, t0) && !Due(rec, true, t0.Add(RefreshInterval)) {
			t.Fatalf("seed %d: checked_at %s の open の写しを、今 %s から %s 後に引き直さない", seed, checked.Format(time.TimeOnly), t0.Format(time.TimeOnly), RefreshInterval)
		}
	}
}
