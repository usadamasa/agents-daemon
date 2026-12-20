package config

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// durationFields は Load の出力のうち時間の長さとして使う欄と、使う側が掛ける単位。
var durationFields = []struct {
	key  string
	get  func(Config) int
	unit time.Duration
}{
	{"pollIntervalSeconds", func(c Config) int { return c.PollIntervalSeconds }, time.Second},
	{"idleShutdownMinutes", func(c Config) int { return c.IdleShutdownMinutes }, time.Minute},
	{"submitDelayMs", func(c Config) int { return c.SubmitDelayMs }, time.Millisecond},
}

// Load が採った秒数・分数は、使う側が単位を掛けて time.Duration にしても溢れず、負にならない。
func TestLoad_時間の設定はDurationにしても溢れない(t *testing.T) {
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
