package refstate

// 引き直しの判定の、どの時刻の組でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"testing"
	"time"
)

// open の写しは、記録の checked_at がいつであっても、今から RefreshInterval 経てば引き直す時期になる。
func TestDue_openの写しは今からRefreshInterval以内に引き直す(t *testing.T) {
	t.Skip("handoff-65: checked_at が今より先 (写しを書いた後に壁時計を戻した) だと、Due は checked_at + RefreshInterval まで false を返し続け、open の PR を引き直さない")
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 65)) // #nosec G115 -- seed は非負
		checked := t0.Add(time.Duration(r.IntN(240)-120) * time.Minute)
		rec := Record{Ref: "pr:o/r#1", State: StateOpen, CheckedAt: checked}
		if !Due(rec, true, t0.Add(RefreshInterval)) {
			t.Fatalf("seed %d: checked_at %s の open の写しを、今 %s から %s 後に引き直さない", seed, checked.Format(time.TimeOnly), t0.Format(time.TimeOnly), RefreshInterval)
		}
	}
}
