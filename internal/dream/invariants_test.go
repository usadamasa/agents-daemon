package dream

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// Prune が消すのは harvest、candidates、replays、verdicts の直下の通常ファイルのうち、mtime が保持期間より
// 古いものだけになる。直下の harvest-state.json、ほかのディレクトリ、サブディレクトリとその中身は消さない。
// 戻り値は消した数に一致する。
func TestPrune_保持期間を過ぎた4つの置き場の直下のファイルだけを消す(t *testing.T) {
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	dirs := []string{"harvest", "candidates", "replays", "verdicts", "other", "harvest/sub", "candidates/sub", "."}
	ages := []time.Duration{time.Hour, 89 * 24 * time.Hour, 91 * 24 * time.Hour, 400 * 24 * time.Hour}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		fsys := statefsmem.New()
		root := "/dream"
		if err := fsys.MkdirAll(root, 0o750); err != nil {
			t.Fatal(err)
		}
		var wantGone []string
		for i := range 1 + r.IntN(12) {
			dir := dirs[r.IntN(len(dirs))]
			name := fmt.Sprintf("f%d.jsonl", i)
			if dir == "." && r.IntN(2) == 0 {
				name = "harvest-state.json"
			}
			age := ages[r.IntN(len(ages))]
			path := writeAged(t, fsys, filepath.Join(root, dir), name, now, age)
			if slices.Contains([]string{"harvest", "candidates", "replays", "verdicts"}, dir) && age > 90*24*time.Hour {
				wantGone = append(wantGone, path)
			}
		}
		// 古い空のサブディレクトリも置く。
		if r.IntN(2) == 0 {
			sub := filepath.Join(root, "replays", "empty")
			if err := fsys.MkdirAll(sub, 0o750); err != nil {
				t.Fatal(err)
			}
			old := now.Add(-400 * 24 * time.Hour)
			if err := fsys.Chtimes(sub, old, old); err != nil {
				t.Fatal(err)
			}
		}
		before := map[string]bool{}
		// FS の根から全体を見るので、root の外で消えたものも拾う。
		walk := func() map[string]bool {
			out := map[string]bool{}
			if err := afero.Walk(fsys, "/", func(p string, _ fs.FileInfo, err error) error {
				out[p] = true
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return out
		}
		for p := range walk() {
			before[p] = true
		}
		removed, err := Prune(fsys, root, now)
		if err != nil {
			t.Fatalf("seed=%d: %v", seed, err)
		}
		after := walk()
		var gone []string
		for p := range before {
			if !after[p] {
				gone = append(gone, p)
			}
		}
		slices.Sort(gone)
		slices.Sort(wantGone)
		if !slices.Equal(gone, wantGone) {
			t.Fatalf("seed=%d: 消えたもの %v, 消えるべきもの %v", seed, gone, wantGone)
		}
		if removed != len(gone) {
			t.Fatalf("seed=%d: 戻り値 %d, 消えた数 %d", seed, removed, len(gone))
		}
	}
}
