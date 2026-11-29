package ratelimit

import (
	"math/rand/v2"
	"testing"
	"time"
)

const roundTripSeeds = 300

// randomWindow は nil (観測に無い)、解除時刻がゼロ値のウィンドウ、2020 年から 2040 年のナノ秒まで持つ解除時刻のウィンドウを作る。
func randomWindow(r *rand.Rand) *Window {
	switch r.IntN(4) {
	case 0:
		return nil
	case 1:
		return &Window{UsedPercentage: randomUsed(r)}
	default:
		base := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
		at := time.Unix(base+r.Int64N(20*365*24*3600), r.Int64N(int64(time.Second)))
		return &Window{UsedPercentage: randomUsed(r), ResetsAt: at}
	}
}

func randomUsed(r *rand.Rand) float64 {
	if r.IntN(2) == 0 {
		return float64(r.IntN(101))
	}
	return r.Float64() * 100
}

// Write して Load すると、使用率は同じ値に、解除時刻は秒へ切り捨てた時刻に戻る。解除時刻がゼロ値のウィンドウと
// 書かなかったウィンドウは「無い」(Has… が偽で使用率 0 か書いた値、解除時刻はゼロ値) になる。
func TestWriteLoad_書いた値が秒の精度で戻る(t *testing.T) {
	s := New(t.TempDir())
	for seed := range roundTripSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), 66)) // #nosec G115 -- seed は非負
		five, seven := randomWindow(r), randomWindow(r)
		if five == nil && seven == nil {
			continue
		}
		observed := time.Unix(1_760_000_000+r.Int64N(1_000_000), r.Int64N(int64(time.Second)))
		const sid = "s1"
		if err := s.Write(sid, observed, five, seven); err != nil {
			t.Fatalf("seed %d: Write error = %v", seed, err)
		}
		got, err := s.Load(sid)
		if err != nil || got == nil {
			t.Fatalf("seed %d: Load = (%v, %v)", seed, got, err)
		}
		if got.SessionID != sid || !got.ObservedAt.Equal(observed.Truncate(time.Second)) {
			t.Fatalf("seed %d: Load = session %q observed %v, want %q %v", seed, got.SessionID, got.ObservedAt, sid, observed.Truncate(time.Second))
		}
		checkWindow(t, seed, "5 時間", five, got.HasFiveHour(), got.FiveHourUsed, got.FiveHourResetsAt)
		checkWindow(t, seed, "7 日", seven, got.HasSevenDay(), got.SevenDayUsed, got.SevenDayResetsAt)
	}
}

func checkWindow(t *testing.T, seed int, name string, w *Window, has bool, used float64, resetsAt time.Time) {
	t.Helper()
	if w == nil {
		if has || used != 0 || !resetsAt.IsZero() {
			t.Fatalf("seed %d: 書かなかった %s のウィンドウが (has=%v used=%v resets=%v) で戻った", seed, name, has, used, resetsAt)
		}
		return
	}
	if used != w.UsedPercentage {
		t.Fatalf("seed %d: %s の使用率 %v が %v で戻った", seed, name, w.UsedPercentage, used)
	}
	if w.ResetsAt.IsZero() {
		if has || !resetsAt.IsZero() {
			t.Fatalf("seed %d: 解除時刻がゼロ値の %s のウィンドウが has=%v resets=%v で戻った", seed, name, has, resetsAt)
		}
		return
	}
	if !has || !resetsAt.Equal(w.ResetsAt.Truncate(time.Second)) {
		t.Fatalf("seed %d: %s の解除時刻 %v が has=%v resets=%v で戻った (want %v)", seed, name, w.ResetsAt, has, resetsAt, w.ResetsAt.Truncate(time.Second))
	}
}
