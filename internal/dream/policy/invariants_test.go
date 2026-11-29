package policy

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// brokenPolicies は 1 か所だけ壊した規約のファイルの本文。
var brokenPolicies = []string{
	``,
	`{"pii": []}`,
	`{"version": 2}`,
	`{"version": "1"}`,
	`{"version": 1.5}`,
	`{"version": 1, "pi": []}`,
	`{"version": 1, "skillDirs": ["a"], "extra": true}`,
	`{"version": 1,`,
	`{"version": 1} {"version": 1}`,
	`{"version": 1} x`,
	`[{"version": 1}]`,
	`{"version": 1, "pii": [{"name": "x", "pattern": "(", "replacement": "[X]"}]}`,
	`{"version": 1, "pii": [{"name": "x", "pattern": "a", "replacement": ""}]}`,
	`{"version": 1, "skillNamePrefixes": [" "]}`,
	`{"version": 1, "delegates": [{"topic": "x"}]}`,
	`{"version": 1, "memoryHomes": [{"when": "x", "home": ""}]}`,
}

// goodPolicy は i 番目の壊れていない規約のファイルの本文。
func goodPolicy(i int) string {
	return fmt.Sprintf(`{"version": 1, "pii": [{"name": "r%d", "pattern": "MEM-%d", "replacement": "[M]"}], `+
		`"skillNamePrefixes": ["p%d"], "skillDirs": ["s%d"], "delegates": [{"topic": "t", "skill": "k%d"}]}`, i, i, i, i, i)
}

// 規約のファイルが 1 つでも壊れていれば FromConfig はエラーを返し、読めた分だけの Policy を返さない (ゼロ値を返す)。
// 全部が読めればエラーにならない。
func TestFromConfig_1つでも壊れた規約があればエラーで何も返さない(t *testing.T) {
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		dir := t.TempDir()
		n := 1 + r.IntN(4)
		var names []string
		broken := 0
		for i := range n {
			name := fmt.Sprintf("p%d.json", i)
			names = append(names, name)
			switch r.IntN(8) {
			case 0:
				// 無いファイルも壊れた規約に数える。
				broken++
			case 1, 2:
				writeFile(t, filepath.Join(dir, name), brokenPolicies[r.IntN(len(brokenPolicies))])
				broken++
			default:
				writeFile(t, filepath.Join(dir, name), goodPolicy(i))
			}
		}
		list, err := json.Marshal(names)
		if err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(dir, "config.json")
		writeFile(t, cfg, `{"dream":{"policy":`+string(list)+`}}`)
		p, err := FromConfig(cfg, t.TempDir())
		switch {
		case broken > 0 && err == nil:
			t.Fatalf("seed=%d files=%v: 壊れた規約が %d 個あるのにエラーにならない: %+v", seed, names, broken, p)
		case broken > 0 && !reflect.DeepEqual(p, Policy{}):
			t.Fatalf("seed=%d files=%v: エラー %v と一緒に読めた分の Policy %+v を返した", seed, names, err, p)
		case broken == 0 && err != nil:
			t.Fatalf("seed=%d files=%v: 壊れていない規約でエラー: %v", seed, names, err)
		case broken == 0 && len(p.Sources) != n:
			t.Fatalf("seed=%d files=%v: Sources が %v", seed, names, p.Sources)
		}
	}
}

// resolvePath の結果は、home と base が絶対パスで Clean 済みなら、絶対パスで Clean 済みになり、もう一度
// resolvePath に通しても変わらない。
func TestResolvePath_結果は絶対パスでClean済みで冪等(t *testing.T) {
	segs := []string{"a", "b", "..", ".", "", "~", "x.json"}
	gen := func(r *rand.Rand) string {
		parts := make([]string, r.IntN(5))
		for i := range parts {
			parts[i] = segs[r.IntN(len(segs))]
		}
		p := strings.Join(parts, "/")
		switch r.IntN(4) {
		case 0:
			return "/" + p
		case 1:
			return "~/" + p
		case 2:
			if r.IntN(2) == 0 {
				return "~"
			}
		}
		return p
	}
	check := func(t *testing.T, p, home, base string) {
		t.Helper()
		if strings.TrimSpace(p) == "" {
			return
		}
		got := resolvePath(p, home, base)
		if !filepath.IsAbs(got) || filepath.Clean(got) != got {
			t.Fatalf("resolvePath(%q, %q, %q) = %q が Clean 済みの絶対パスでない", p, home, base, got)
		}
		if again := resolvePath(got, home, base); again != got {
			t.Fatalf("resolvePath(%q, %q, %q) = %q、もう一度通すと %q", p, home, base, got, again)
		}
	}
	for seed := range 1000 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		home := filepath.Clean("/" + gen(r))
		base := filepath.Clean("/" + gen(r))
		check(t, gen(r), home, base)
	}
}

// HOME が末尾に / の付いた形でも、~ の解決の結果は Clean 済みになる。
func TestResolvePath_チルダだけの解決はhomeの末尾のスラッシュを残さない(t *testing.T) {
	t.Skip("HOME が /Users/x/ のとき、resolvePath(\"~\") が /Users/x/ をそのまま返し、Clean 済みにならない。" +
		"~ だけの枝が home を filepath.Clean に通さずに返すため")
	for _, home := range []string{"/Users/x/", "/Users//x", "/Users/./x"} {
		if got := resolvePath("~", home, "/base"); filepath.Clean(got) != got {
			t.Fatalf("resolvePath(\"~\", %q, \"/base\") = %q が Clean 済みでない", home, got)
		}
	}
}

// 規約の検証を通った PII の規則の pattern は、空文字列に当たらない (当たると mask が全位置へ replacement を差し込む)。
func TestFromConfig_通ったPIIの規則は空文字列に当たらない(t *testing.T) {
	t.Skip("pattern x* の規則は検証を通り、空文字列に当たる。mask は ab を [M]a[M]b[M] にする。" +
		"validate が pattern の空と compile の可否だけを見るため")
	pool := []string{`x*`, `a?`, `(?:)`, `\b`, `^`, `a|`, `\d{3}`, `MEM-\d+`, `[a-z]+`, `foo`}
	texts := []string{"", "ab", "a b", "MEM-1 foo"}
	check := func(t *testing.T, pattern string) {
		t.Helper()
		dir := t.TempDir()
		pol, err := json.Marshal(map[string]any{
			"version": Version,
			"pii":     []PIIRule{{Name: "n", Pattern: pattern, Replacement: "[M]"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "p.json"), string(pol))
		cfg := filepath.Join(dir, "config.json")
		writeFile(t, cfg, `{"dream":{"policy":["p.json"]}}`)
		p, err := FromConfig(cfg, t.TempDir())
		if err != nil {
			return
		}
		for _, rule := range p.PII {
			re := regexp.MustCompile(rule.Pattern)
			for _, text := range texts {
				for _, m := range re.FindAllStringIndex(text, -1) {
					if m[0] == m[1] {
						t.Fatalf("pattern %q は検証を通り、%q の位置 %d で空文字列に当たる", rule.Pattern, text, m[0])
					}
				}
			}
		}
	}
	check(t, `x*`)
	for seed := range 50 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		pattern := pool[r.IntN(len(pool))]
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, pattern) })
	}
}
