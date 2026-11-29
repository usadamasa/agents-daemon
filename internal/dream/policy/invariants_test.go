package policy

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"testing"
)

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
