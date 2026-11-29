package sessionstate

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

func noEnv(string) string { return "" }

// windowKind は statusline の入力の 1 ウィンドウの形。キーごと無い、値が null、値がある、の 3 つ。
type windowKind int

const (
	windowAbsent windowKind = iota
	windowNull
	windowValid
)

func statuslineWith(fiveHour, sevenDay windowKind, resetsAt float64) []byte {
	rl := map[string]any{}
	put := func(key string, k windowKind) {
		switch k {
		case windowNull:
			rl[key] = map[string]any{"used_percentage": nil, "resets_at": nil}
		case windowValid:
			rl[key] = map[string]any{"used_percentage": 12, "resets_at": resetsAt}
		}
	}
	put("five_hour", fiveHour)
	put("seven_day", sevenDay)
	in, _ := json.Marshal(map[string]any{"session_id": "sess-1", "rate_limits": rl})
	return in
}

// 片方のウィンドウが値を持たない描画 (null か、キーごと無い) は、直前に書いた 7 日のウィンドウを消さない。
// 5 時間のウィンドウが null の描画は rate-limits を書き換えない。
func TestIngestStatusline_値の無いウィンドウは直前の値を失わない(t *testing.T) {
	t.Skip("runtime-68: 5 時間が有効で 7 日のキーが無い (か null の) 描画は 5 時間だけを書き、" +
		"ratelimit.Write がファイルを丸ごと置き換えるので、前の描画で書いた 7 日のウィンドウが消える。")
	kinds := []windowKind{windowAbsent, windowNull, windowValid}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		path := mustPath(t, s, "sess-1")
		now := ingestNow
		var log [][2]windowKind
		for step := range 12 {
			fh, sd := kinds[r.IntN(3)], kinds[r.IntN(3)]
			if seed == 0 {
				// 両方が有効な描画の次に、7 日のキーが無い描画。
				fh, sd = windowValid, windowValid
				if step == 1 {
					sd = windowAbsent
				}
			}
			log = append(log, [2]windowKind{fh, sd})
			before, _ := os.ReadFile(path) // #nosec G304 -- t.TempDir の下
			prev, _ := s.RateLimits.Load("sess-1")
			now = now.Add(time.Minute)
			if err := s.ingestStatuslineWithEnv(statuslineWith(fh, sd, float64(now.Add(time.Hour).Unix())), noEnv, now); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(path) // #nosec G304 -- t.TempDir の下
			cur, _ := s.RateLimits.Load("sess-1")
			if fh == windowNull && string(before) != string(after) {
				t.Fatalf("seed %d: 5 時間が null の描画で rate-limits を書き換えた。入力の列 %v", seed, log)
			}
			if sd != windowValid && prev.HasSevenDay() && !cur.HasSevenDay() {
				t.Fatalf("seed %d: 7 日に値の無い描画で直前の 7 日のウィンドウが消えた。入力の列 (5 時間, 7 日; 0 無し 1 null 2 値) %v", seed, log)
			}
		}
	}
}

// statusline の resets_at は書いた後に読み直すと、入力の秒 (小数は切り捨て) と同じ時刻になるか、書かれない。
// int64 に収まらない値を別の時刻として書かない。
func TestIngestStatusline_resets_atを別の時刻にしない(t *testing.T) {
	t.Skip("runtime-69: `resets_at: 1e30` は int64 の範囲外で、int64(*w.ResetsAt) の変換が実装依存の値 " +
		"(arm64 では最大値に張り付く) になり、その値を解除時刻として書く。")
	edges := []float64{1e30, -1e30, 9.3e18, -9.3e18, math.MaxFloat64, 1786851000, 1786851000.7, 0.5, 1}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		v := edges[r.IntN(len(edges))]
		if r.IntN(3) == 0 {
			v = (r.Float64()*2 - 1) * math.Pow(10, float64(r.IntN(31)))
		}
		if seed == 0 {
			v = 1e30
		}
		s := New(t.TempDir())
		if err := s.ingestStatuslineWithEnv(statuslineWith(windowValid, windowAbsent, v), noEnv, ingestNow); err != nil {
			t.Fatal(err)
		}
		state, err := s.RateLimits.Load("sess-1")
		if err != nil {
			t.Fatal(err)
		}
		if !state.HasFiveHour() {
			continue
		}
		inRange := v > -9.2e18 && v < 9.2e18
		if !inRange || state.FiveHourResetsAt.Unix() != int64(v) {
			t.Fatalf("seed %d: resets_at %v を %v (unix %d) として書いた", seed, v, state.FiveHourResetsAt, state.FiveHourResetsAt.Unix())
		}
	}
}
