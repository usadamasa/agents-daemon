package statusline

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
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
		// state はメモリ上に置く。settings.json は Run が OS から読まないことを確かめるので OS に置く。
		fsys := statefsmem.New()
		p := apppath.New(home, filepath.Join(home, "state"), "")
		run := func() string {
			out, _ := Run(strings.NewReader(string(stdin)), fsys, p, filepath.Join(home, ".claude"), getenv, renderNow)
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

// textFields は stdin の文字列欄のうち描画に出るもの。
var textFields = []struct {
	name string
	set  func(fields map[string]any, v string)
}{
	{"model.display_name", func(f map[string]any, v string) { f["model"] = map[string]any{"display_name": v} }},
	{"workspace.git_worktree", func(f map[string]any, v string) { workspace(f)["git_worktree"] = v }},
	{"workspace.current_dir", func(f map[string]any, v string) { workspace(f)["current_dir"] = v }},
	{"output_style.name", func(f map[string]any, v string) { f["output_style"] = map[string]any{"name": v} }},
	{"version", func(f map[string]any, v string) { f["version"] = v }},
	{"effort.level", func(f map[string]any, v string) { f["effort"] = map[string]any{"level": v} }},
}

func workspace(f map[string]any) map[string]any {
	if w, ok := f["workspace"].(map[string]any); ok {
		return w
	}
	w := map[string]any{}
	f["workspace"] = w
	return w
}

// 描画の行数はモードだけで決まる。hidden は空、compact は改行を含まない 1 行、full は改行がちょうど 2 つの 3 行で、
// stdin の文字列欄に改行や CR が入っていても変わらない。
func TestRender_行数はモードだけで決まる(t *testing.T) {
	values := []string{"x", "a\nb", "a\r\nb", "\n", "/tmp/a\nb", "high"}
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		fields := map[string]any{}
		var used []string
		for _, f := range textFields {
			if r.IntN(2) == 0 {
				v := values[r.IntN(len(values))]
				f.set(fields, v)
				used = append(used, fmt.Sprintf("%s=%q", f.name, v))
			}
		}
		if seed == 0 {
			textFields[2].set(fields, "/a/b\nc")
			used = append(used, `workspace.current_dir="/a/b\nc"`)
		}
		in, err := parseInput(statuslineJSON(t, fields))
		if err != nil {
			t.Fatal(err)
		}
		for m, want := range map[mode]int{ModeCompact: 0, ModeFull: 2} {
			out := view{input: in, Mode: m}.render(renderNow)
			if got := strings.Count(out, "\n"); got != want || strings.Contains(out, "\r") {
				t.Fatalf("seed %d mode=%d %v: 改行が %d 個 (want %d)\n%q", seed, m, used, got, want, out)
			}
		}
		if out := (view{input: in, Mode: ModeHidden}).render(renderNow); out != "" {
			t.Fatalf("seed %d %v: hidden が空でない: %q", seed, used, out)
		}
	}
}

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

// 描画のどの行も、COLUMNS の幅に収まる。表示幅は ANSI の色を除いた rune の数を下限として測る。
func TestRender_どの行もCOLUMNSの幅に収まる(t *testing.T) {
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		cols := 60 + r.IntN(141)
		dir := "/" + strings.Repeat("d", 1+r.IntN(100))
		branch := strings.Repeat("b", r.IntN(40))
		if seed == 0 {
			cols, dir, branch = 100, "/"+strings.Repeat("d", 79), strings.Repeat("b", 30)
		}
		v := view{
			input: input{
				Model: "Opus 4.7", CurrentDir: dir, Worktree: strings.Repeat("w", r.IntN(20)), Effort: "xhigh",
				Version: "2.1.330", ContextTokens: 123456, ContextPercent: 61,
			},
			Mode:   modeFor(strconv.Itoa(cols)),
			Branch: branch,
		}
		for i, line := range lines(v.render(renderNow)) {
			if width := utf8.RuneCountInString(ansiEscape.ReplaceAllString(line, "")); width > cols {
				t.Fatalf("seed %d COLUMNS=%d dir=%d 文字 branch=%d 文字: %d 行目の幅 %d > %d\n%q", seed, cols, len(dir), len(branch), i+1, width, cols, line)
			}
		}
	}
}

// 1 行目の右端の名前 (ListAgents の名前) は左の項目を変えない。名前を足した 1 行目は、名前の無い 1 行目で始まり、
// 名前を出したときは Claude Code が使える幅 (COLUMNS - claudeCodeMargin) に収まる。
func TestRender_名前は1行目の左の項目を変えず使える幅に収まる(t *testing.T) {
	names := []string{"", "x", "fix-login-redirect", strings.Repeat("n", 120), "日本語の題", "a\nb"}
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		cols := 100 + r.IntN(101)
		if r.IntN(5) == 0 {
			cols = unknownColumns
		}
		v := view{
			input: input{
				Model: "Opus 4.7", CurrentDir: "/tmp", Effort: "xhigh", Version: "2.1.336",
				OutputStyle: strings.Repeat("o", r.IntN(80)),
			},
			Mode:    ModeFull,
			Columns: cols,
		}
		plain := lines(v.render(renderNow))[0]
		v.PeerName = names[r.IntN(len(names))]
		first := lines(v.render(renderNow))[0]
		fail := func(msg string) {
			t.Fatalf("seed %d COLUMNS=%d peer=%q: %s\nplain %q\nfirst %q", seed, cols, v.PeerName, msg, plain, first)
		}
		if !strings.HasPrefix(first, plain) {
			fail("左の項目が変わった")
		}
		if first != plain && cols != unknownColumns && visibleWidth(first) > cols-claudeCodeMargin {
			fail("名前を足した行が使える幅を超えた")
		}
	}
}

var percentShown = regexp.MustCompile(`(-?[0-9]+)%`)

// stdin の使用率 (context と rate_limits の used_percentage) がどんな数でも、描画に出る使用率は 0 から 100 に収まる。
func TestRender_描画に出る使用率は0から100に収まる(t *testing.T) {
	values := []float64{-5, 250, 0, 49.5, 100, 100.4, -0.4}
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		pick := func() float64 { return values[r.IntN(len(values))] }
		ctx, five, seven := pick(), pick(), pick()
		if seed == 0 {
			ctx = -5
		}
		fields := map[string]any{
			"context_window": map[string]any{"used_percentage": ctx},
			"rate_limits": map[string]any{
				"five_hour": map[string]any{"used_percentage": five},
				"seven_day": map[string]any{"used_percentage": seven},
			},
		}
		in, err := parseInput(statuslineJSON(t, fields))
		if err != nil {
			t.Fatal(err)
		}
		out := view{input: in, Mode: ModeFull}.render(renderNow)
		for _, m := range percentShown.FindAllStringSubmatch(out, -1) {
			if n, _ := strconv.Atoi(m[1]); n < 0 || n > 100 {
				t.Fatalf("seed %d context=%v 5h=%v 7d=%v: 使用率 %s%% を出した\n%q", seed, ctx, five, seven, m[1], out)
			}
		}
	}
}

// stdin の数値欄が int64 の範囲を大きく超えても (1e30、-1e308 など)、parseInput と描画は panic せずに終わる。
func TestRender_巨大な数でも落ちない(t *testing.T) {
	values := []float64{1e30, -1e30, 1e308, -1e308, 9.3e18, -9.3e18, 0}
	for seed := range statuslineSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		pick := func() float64 { return values[r.IntN(len(values))] }
		fields := map[string]any{
			"cost":           map[string]any{"total_cost_usd": pick()},
			"context_window": map[string]any{"total_input_tokens": pick(), "used_percentage": pick()},
			"rate_limits": map[string]any{
				"five_hour": map[string]any{"used_percentage": pick(), "resets_at": pick()},
				"seven_day": map[string]any{"used_percentage": pick()},
			},
		}
		in, err := parseInput(statuslineJSON(t, fields))
		if err != nil {
			t.Fatalf("seed %d %v: %v", seed, fields, err)
		}
		for _, m := range []mode{ModeFull, ModeCompact} {
			_ = view{input: in, Mode: m}.render(renderNow)
		}
	}
}

// insideByRel は filepath.Rel で cur が project と同じかその配下かを判定する参照の実装。
func insideByRel(cur, project string) bool {
	rel, err := filepath.Rel(project, cur)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// outsideProject は、cur が project と同じかその配下なら偽、そうでなければ真を返す。末尾の `/` や `/` そのものの project でも同じ。
func TestOutsideProject_配下の判定はパスの包含に一致する(t *testing.T) {
	parts := []string{"a", "b", "ab", "a b"}
	randomPath := func(r *rand.Rand) string {
		p := ""
		for range r.IntN(4) {
			p += "/" + parts[r.IntN(len(parts))]
		}
		if p == "" || r.IntN(4) == 0 {
			p += "/"
		}
		return p
	}
	fixed := [][2]string{{"/a/b", "/a/"}, {"/a", "/"}}
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		cur, project := randomPath(r), randomPath(r)
		if seed < len(fixed) {
			cur, project = fixed[seed][0], fixed[seed][1]
		}
		if got, want := outsideProject(cur, project), !insideByRel(cur, project); got != want {
			t.Fatalf("seed %d cur=%q project=%q: outsideProject = %v, want %v", seed, cur, project, got, want)
		}
	}
}

var countdownShape = regexp.MustCompile(`^(?:([0-9]+)h)?([0-9]+)m$`)

// formatCountdown は `<h>h<m>m` か `<m>m` の形で、分は 60 未満、1 時間未満なら時の欄を付けず、表す長さは d を分で
// 切り捨てた長さ (d が負なら 0) に一致する。
func TestFormatCountdown_分で切り捨てた残り時間を時と分で表す(t *testing.T) {
	scales := []time.Duration{time.Nanosecond, time.Second, time.Minute, time.Hour, 1000 * time.Hour}
	for seed := range 5000 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		d := time.Duration(r.Int64N(1000)) * scales[r.IntN(len(scales))]
		d += time.Duration(r.Int64N(int64(time.Minute)))
		if r.IntN(5) == 0 {
			d = -d
		}
		got := formatCountdown(d)
		m := countdownShape.FindStringSubmatch(got)
		if m == nil {
			t.Fatalf("seed %d d=%v: %q が形に合わない", seed, d, got)
		}
		hours, minutes := 0, 0
		if m[1] != "" {
			hours, _ = strconv.Atoi(m[1])
		}
		minutes, _ = strconv.Atoi(m[2])
		want := max(d, 0).Truncate(time.Minute)
		switch {
		case minutes >= 60:
			t.Fatalf("seed %d d=%v: %q の分が 60 以上", seed, d, got)
		case m[1] != "" && hours == 0:
			t.Fatalf("seed %d d=%v: %q は 1 時間未満に時の欄を付けた", seed, d, got)
		case time.Duration(hours)*time.Hour+time.Duration(minutes)*time.Minute != want:
			t.Fatalf("seed %d d=%v: %q は %v を表さない", seed, d, got, want)
		}
	}
}

// 出す量の順。full が最も多く、hidden が最も少ない。
func modeAmount(m mode) int {
	switch m {
	case ModeFull:
		return 2
	case ModeCompact:
		return 1
	default:
		return 0
	}
}

// modeFor は、正の COLUMNS では幅が狭いほど出す量が減り (full、compact、hidden の順に単調)、
// 数として読めない値と 0 以下の値は full にする。
func TestModeFor_幅が狭いほど出す量が減り読めない値はfull(t *testing.T) {
	for seed := range 3000 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		a, b := 1+r.IntN(300), 1+r.IntN(300)
		if a > b {
			a, b = b, a
		}
		ma, mb := modeFor(strconv.Itoa(a)), modeFor(strconv.Itoa(b))
		if modeAmount(ma) > modeAmount(mb) {
			t.Fatalf("seed %d: COLUMNS=%d の %v が、より広い COLUMNS=%d の %v より多く出す", seed, a, ma, b, mb)
		}
	}
	for _, v := range []string{"", "abc", "0", "-1", "-200", " 80", "80x", "1e3", "99999999999999999999"} {
		if got := modeFor(v); got != ModeFull {
			t.Errorf("modeFor(%q) = %v, want full", v, got)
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
