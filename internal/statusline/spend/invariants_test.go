package spend

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"
)

const spendSeeds = 300

// spendBase は日付の列の起点。12 時に置き、どの日付も時差で前後の日へずれない。
var spendBase = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

// step は 1 回の描画。day は spendBase からの日数、total はその時点のセッションの累計 (USD)。
type step struct {
	day   int
	total float64
}

func dayOf(day int) time.Time {
	return spendBase.AddDate(0, 0, day)
}

// replay は steps を順に Record し、最後の時刻を返す。
func replay(t *testing.T, l Ledger, sid string, steps []step) {
	t.Helper()
	for _, s := range steps {
		if err := l.Record(sid, s.total, dayOf(s.day)); err != nil {
			t.Fatalf("Record(%v): %v", s, err)
		}
	}
}

// spentByDay は sid の残っている記録を日付ごとの spent にする。
func spentByDay(t *testing.T, l Ledger, sid string) map[string]float64 {
	t.Helper()
	days, err := l.days()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, d := range days {
		if r, ok := readRecord(filepath.Join(l.Dir, d, sid+".json")); ok {
			out[d] = r.spent()
		}
	}
	return out
}

// consumedByDay は時刻が進む steps から、日ごとに実際に増えた額 (その日の最後の累計と前の日の最後の累計の差) を求める。
func consumedByDay(steps []step) map[string]float64 {
	out := map[string]float64{}
	prev := 0.0
	for i, s := range steps {
		if i+1 < len(steps) && steps[i+1].day == s.day {
			continue
		}
		out[dayOf(s.day).Format(dayLayout)] = s.total - prev
		prev = s.total
	}
	return out
}

// randomSteps は日付が進み、累計が減らない列を引く。日付の間隔は maxGap 日まで。累計は整数にして浮動小数の誤差を避ける。
func randomSteps(r *rand.Rand, maxGap int) []step {
	var steps []step
	day, total := 0, 0.0
	for range 1 + r.IntN(12) {
		day += r.IntN(maxGap + 1)
		total += float64(r.IntN(5))
		steps = append(steps, step{day, total})
	}
	return steps
}

func checkConsumed(t *testing.T, label string, steps []step, l Ledger) {
	t.Helper()
	got := spentByDay(t, l, "s")
	want := consumedByDay(steps)
	for d, spent := range got {
		if !nearly(spent, want[d]) {
			t.Fatalf("%s steps=%v: %s の spent = %v, want %v (全体 %v)", label, steps, d, spent, want[d], got)
		}
	}
}

// 日付が進み累計が減らないセッションでは、各日の spent はその日に増えた額になり、全日の spent の合計は最後の累計に一致する。
// 合算は Day が 0 以上で Month を超えない。
func TestRecord_各日のspentはその日に増えた額になる(t *testing.T) {
	for seed := range spendSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		steps := randomSteps(r, 3)
		l := New(t.TempDir())
		replay(t, l, "s", steps)
		label := fmt.Sprintf("seed %d", seed)
		checkConsumed(t, label, steps, l)

		sum := 0.0
		for _, v := range spentByDay(t, l, "s") {
			sum += v
		}
		if last := steps[len(steps)-1].total; !nearly(sum, last) {
			t.Fatalf("%s steps=%v: spent の合計 %v, want %v", label, steps, sum, last)
		}
		got, err := l.Sum(dayOf(steps[len(steps)-1].day))
		if err != nil {
			t.Fatal(err)
		}
		if got.Day < 0 || got.Day > got.Month+1e-9 {
			t.Fatalf("%s steps=%v: Sum = %+v", label, steps, got)
		}
	}
}

// 累計が前の日より小さくなっても (--continue で別の累計から始まる、session ID の再利用)、どの日の spent も負にならない。
func TestRecord_spentは負にならない(t *testing.T) {
	t.Skip("misc-80: 日 D1 に累計 10、D2 の最初の書き込みで累計 3 だと、D2 の carried が 10 になり spent が -7 になる。")
	for seed := range spendSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		var steps []step
		day := 0
		for range 1 + r.IntN(8) {
			day += r.IntN(3)
			steps = append(steps, step{day, float64(r.IntN(20))})
		}
		if seed == 0 {
			steps = []step{{0, 10}, {1, 3}}
		}
		l := New(t.TempDir())
		replay(t, l, "s", steps)
		for d, spent := range spentByDay(t, l, "s") {
			if spent < 0 {
				t.Fatalf("seed %d steps=%v: %s の spent = %v", seed, steps, d, spent)
			}
		}
	}
}

// 時計が前後しても (日付が戻る描画を挟んでも)、累計が減らないセッションの全日の spent の合計は最後の累計に一致する。
func TestRecord_時計が戻ってもspentの合計は最後の累計になる(t *testing.T) {
	t.Skip("misc-80: D2 に累計 8、時計が戻った D1 に 10、また D2 に 12 と書くと、D1 は未来の D2 を繰り越しに数えて spent 2、D2 は前の carried 0 のまま spent 12 になり、合計が 14 になる。")
	for seed := range spendSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		var steps []step
		total := 0.0
		for range 1 + r.IntN(8) {
			total += float64(r.IntN(5))
			steps = append(steps, step{r.IntN(4), total})
		}
		if seed == 0 {
			steps = []step{{1, 8}, {0, 10}, {1, 12}}
		}
		l := New(t.TempDir())
		replay(t, l, "s", steps)
		sum := 0.0
		for _, v := range spentByDay(t, l, "s") {
			sum += v
		}
		if last := steps[len(steps)-1].total; !nearly(sum, last) {
			t.Fatalf("seed %d steps=%v: spent の合計 %v, want %v (%v)", seed, steps, sum, last, spentByDay(t, l, "s"))
		}
	}
}

// 保持期間を過ぎた日の記録を消しても、残っている日の spent はその日に増えた額のままになる (保持期間より長く続くセッションでも)。
func TestRecord_保持期間を過ぎた日を消しても残る日のspentは変わらない(t *testing.T) {
	t.Skip("misc-81: 日 0 に累計 10、50 日後の最初の書き込みで累計 20 だと、日 0 の記録を先に消してから繰り越しを数えるので carried が 0 になり、その日の spent が 10 でなく 20 になる。")
	for seed := range spendSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		steps := randomSteps(r, 30)
		if seed == 0 {
			steps = []step{{0, 10}, {50, 20}}
		}
		l := New(t.TempDir())
		replay(t, l, "s", steps)
		checkConsumed(t, fmt.Sprintf("seed %d", seed), steps, l)
	}
}
