package config

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/runtime/detect"
)

func loadRaw(t *testing.T, raw map[string]any) Config {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// durationFields は Load の出力のうち時間の長さとして使う欄と、使う側が掛ける単位 (倍率込みの最大)。
// pollIntervalSeconds は待機の延長で 12 倍して秒にする。
var durationFields = []struct {
	key  string
	get  func(Config) int
	unit time.Duration
}{
	{"pollIntervalSeconds", func(c Config) int { return c.PollIntervalSeconds }, 12 * time.Second},
	{"marginSeconds", func(c Config) int { return c.MarginSeconds }, time.Second},
	{"transientWaitSeconds", func(c Config) int { return c.TransientWaitSeconds }, time.Second},
	{"transientMaxWaitSeconds", func(c Config) int { return c.TransientMaxWaitSeconds }, time.Second},
	{"idleShutdownMinutes", func(c Config) int { return c.IdleShutdownMinutes }, time.Minute},
	{"menuDismissDelayMs", func(c Config) int { return c.MenuDismissDelayMs }, time.Millisecond},
	{"submitDelayMs", func(c Config) int { return c.SubmitDelayMs }, time.Millisecond},
}

// Load が採った秒数・分数は、使う側が単位を掛けて time.Duration にしても溢れず、負にならない。
func TestLoad_時間の設定はDurationにしても溢れない(t *testing.T) {
	t.Skip("runtime-23: `pollIntervalSeconds: 9223372037` (下限 1 だけを見る) などの大きい値を Load がそのまま採り、" +
		"time.Duration に秒を掛けると int64 を溢れて負になる。")
	edges := []int{1, 59, 3600, 9223372037, 153722868, math.MaxInt32, 9223372036, math.MaxInt64}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		raw := map[string]any{}
		for i, f := range durationFields {
			v := edges[r.IntN(len(edges))]
			if r.IntN(3) == 0 {
				v = r.IntN(math.MaxInt)
			}
			if seed == 0 && i == 0 {
				v = 9223372037
			}
			raw[f.key] = v
		}
		cfg := loadRaw(t, raw)
		for _, f := range durationFields {
			v := f.get(cfg)
			d := time.Duration(v) * f.unit
			if d < 0 || int(d/f.unit) != v {
				t.Fatalf("seed %d: %s = %d を %v 単位にすると %v (溢れた)。入力 %v", seed, f.key, v, f.unit, d, raw)
			}
		}
	}
}

// Load が採った retryMessage は、送った後に入力行へエコーされても、待機明けの通知欄の判定を変えない。
func TestLoad_再開の文面は通知欄の判定に一致しない(t *testing.T) {
	t.Skip("runtime-51: `retryMessage: \"usage limit has reset, press enter to continue\"` を Load が採り、" +
		"入力行へエコーされたその文面を ClassifyScreen が resume-ready と読む。")
	messages := []string{
		"usage limit has reset, press enter to continue",
		"Continue where you left off.",
		"続けて",
		"Your usage limit has reset",
		"press enter to continue",
		"Usage limit reached · continuing automatically",
		"retrying in a moment · attempt 1/3",
		"continuing now at lower priority",
		"please go on",
	}
	r := rand.New(rand.NewPCG(1, 0))
	for i := range 300 {
		msg := messages[0]
		if i > 0 {
			msg = messages[r.IntN(len(messages))]
		}
		cfg := loadRaw(t, map[string]any{"retryMessage": msg})
		if cfg.RetryMessage != msg {
			// Load が退けた文面は送らない。
			continue
		}
		screen := "⏺ You've hit your session limit · resets 7:50pm (Asia/Tokyo)\n\n❯ " + cfg.RetryMessage + "\n"
		if got := detect.ClassifyScreen(screen, cfg.DetectionTailLines); got != detect.HintNone {
			t.Fatalf("retryMessage %q を Load が採り、エコーされた画面の通知欄の判定が %v になる", msg, got)
		}
	}
}
