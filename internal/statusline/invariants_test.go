package statusline

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
)

const statuslineSeeds = 300

var effortLevels = []string{"low", "medium", "high", "xhigh", "max", "ultra"}

// statuslineJSON は stdin の JSON を組む。fields の値が nil の欄は書かない。
func statuslineJSON(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// writeEffortLevel は dir/settings.json に effortLevel を書く。
func writeEffortLevel(t *testing.T, dir, level string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), fmt.Appendf(nil, `{"effortLevel": %q}`, level), 0o600); err != nil {
		t.Fatal(err)
	}
}

// statusline の effort は stdin の effort.level だけで決まり、CLAUDE_CONFIG_DIR の有無とどの設定ディレクトリの
// settings.json にも依らない (#384)。settings.json を置く前と後で描画は 1 バイトも変わらない。
func TestRun_effortはstdinだけで決まりsettings_jsonに依らない(t *testing.T) {
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		home := t.TempDir()
		t.Setenv("HOME", home)
		configDir := ""
		if r.IntN(2) == 0 {
			configDir = t.TempDir()
		}
		t.Setenv("CLAUDE_CONFIG_DIR", configDir)

		stdinEffort := ""
		fields := map[string]any{"model": map[string]any{"display_name": "Opus"}, "session_id": fmt.Sprintf("sess-%d", seed)}
		if r.IntN(2) == 0 {
			stdinEffort = effortLevels[r.IntN(len(effortLevels))]
			fields["effort"] = map[string]any{"level": stdinEffort}
		}
		stdin := statuslineJSON(t, fields)
		getenv := func(k string) string {
			return map[string]string{"HOME": home, "COLUMNS": "200"}[k]
		}
		p := apppath.New(home, filepath.Join(home, "state"), "")
		run := func() string {
			out, _ := Run(strings.NewReader(string(stdin)), p, getenv, renderNow)
			return out
		}

		before := run()
		var placed []string
		if r.IntN(3) != 0 {
			level := effortLevels[r.IntN(len(effortLevels))]
			writeEffortLevel(t, filepath.Join(home, ".claude"), level)
			placed = append(placed, "~/.claude="+level)
		}
		if configDir != "" && r.IntN(3) != 0 {
			level := effortLevels[r.IntN(len(effortLevels))]
			writeEffortLevel(t, configDir, level)
			placed = append(placed, "CLAUDE_CONFIG_DIR="+level)
		}
		after := run()

		fail := func(msg string) {
			t.Fatalf("seed %d stdin effort=%q CLAUDE_CONFIG_DIR=%q settings=%v: %s\nbefore:\n%q\nafter:\n%q",
				seed, stdinEffort, configDir, placed, msg, before, after)
		}
		if before != after {
			fail("settings.json を置くと描画が変わった")
		}
		switch n := strings.Count(after, "⚡ "); {
		case stdinEffort == "" && n != 0:
			fail("stdin に effort が無いのに effort を出した")
		case stdinEffort != "" && (n != 1 || !strings.Contains(after, "⚡ "+stdinEffort+reset)):
			fail("stdin の effort をちょうど 1 回出していない")
		}
	}
}

// rate_limits の five_hour と seven_day の任意の部分集合 (used_percentage が null の窓を含む) について、
// full の描画には届いた窓の使用率だけがちょうど 1 回ずつ現れ、どちらも届かなければ ⏳ を出さない (#339)。
func TestRender_届いた利用上限の窓だけをちょうど1回ずつ出す(t *testing.T) {
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		limits := map[string]any{}
		window := func(name string) *int {
			switch r.IntN(3) {
			case 0: // 窓ごと無い
				return nil
			case 1: // 窓の切り替わりで used_percentage と resets_at が null
				limits[name] = map[string]any{"used_percentage": nil, "resets_at": nil}
				return nil
			default:
				p := r.IntN(101)
				w := map[string]any{"used_percentage": p}
				if r.IntN(2) == 0 {
					w["resets_at"] = renderNow.Add(time.Duration(r.IntN(5*3600)) * time.Second).Unix()
				}
				limits[name] = w
				return &p
			}
		}
		five := window("five_hour")
		seven := window("seven_day")
		fields := map[string]any{
			"model":          map[string]any{"display_name": "Opus"},
			"context_window": map[string]any{"total_input_tokens": r.IntN(200000), "used_percentage": r.IntN(101)},
		}
		if len(limits) > 0 || r.IntN(2) == 0 {
			fields["rate_limits"] = limits
		}
		in, err := parseInput(statuslineJSON(t, fields))
		if err != nil {
			t.Fatal(err)
		}
		out := view{input: in, Mode: ModeFull}.render(renderNow)
		fail := func(msg string) {
			t.Fatalf("seed %d rate_limits=%v: %s\n%q", seed, fields["rate_limits"], msg, out)
		}
		check := func(label string, p *int) {
			want := 0
			if p != nil {
				want = 1
				if !strings.Contains(out, fmt.Sprintf("%s %d%%", label, *p)) {
					fail(label + " の使用率が無い")
				}
			}
			if got := strings.Count(out, label+" "); got != want {
				fail(fmt.Sprintf("%s が %d 回出た (want %d)", label, got, want))
			}
		}
		check("5h", five)
		check("7d", seven)
		wantHourglass := 0
		if five != nil || seven != nil {
			wantHourglass = 1
		}
		if got := strings.Count(out, "⏳"); got != wantHourglass {
			fail(fmt.Sprintf("⏳ が %d 回出た (want %d)", got, wantHourglass))
		}
	}
}
