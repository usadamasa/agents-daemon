package policy

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// どんな本文の規約のファイルでも、FromConfig はエラーなら Policy のゼロ値を返し、読めた分だけを返さない。
// エラーにならなかったときは、その本文は後続のデータの無い 1 つの JSON の値で、Sources に載る。
func FuzzFromConfig(f *testing.F) {
	f.Add(goodPolicy(0))
	f.Add(`{"version": 1}`)
	f.Add(`{"version": 1, "skillDirs": ["~/s", "/abs", "../rel"]}`)
	for _, b := range brokenPolicies {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, body string) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "good.json"), goodPolicy(0))
		fuzzed := filepath.Join(dir, "fuzzed.json")
		writeFile(t, fuzzed, body)
		cfg := filepath.Join(dir, "config.json")
		writeFile(t, cfg, `{"dream":{"policy":["good.json","fuzzed.json"]}}`)
		p, err := FromConfig(cfg, t.TempDir())
		if err != nil {
			if !reflect.DeepEqual(p, Policy{}) {
				t.Fatalf("body=%q: エラー %v と一緒に Policy %+v を返した", body, err, p)
			}
			return
		}
		if !json.Valid([]byte(body)) {
			t.Fatalf("body=%q: 1 つの JSON の値でない本文を受け入れた: %+v", body, p)
		}
		if !slices.Contains(p.Sources, fuzzed) {
			t.Fatalf("body=%q: 受け入れた規約が Sources に無い: %v", body, p.Sources)
		}
	})
}
