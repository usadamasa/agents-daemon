package sessionstate

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Prune が消すのは、context の直下のファイルのうち、mtime が保持期間 (7 日) 以上前のものだけ。
// 保持期間の内のファイルとサブディレクトリは残し、返す数は消したファイルの数と一致する。
func TestPrune_保持期間を過ぎたファイルだけを消す(t *testing.T) {
	const retention = 7 * 24 * time.Hour
	now := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 73)) // #nosec G115 -- seed は非負
		s := memStore()
		fsys := s.Context.FS
		type placed struct {
			path     string
			dir      bool
			wantGone bool
			age      time.Duration
		}
		var all []placed
		want := 0
		for i := range r.IntN(10) {
			// 保持期間の前後 2 秒と、ずっと手前・ずっと後を散らす。
			age := retention + time.Duration(r.IntN(5)-2)*time.Second
			switch r.IntN(3) {
			case 0:
				age = time.Duration(r.Int64N(int64(retention)))
			case 1:
				age = retention + time.Duration(r.Int64N(int64(retention)))
			}
			p := placed{path: filepath.Join(s.Context.Dir, fmt.Sprintf("f%d.json", i)), dir: r.IntN(5) == 0, age: age}
			if p.dir {
				if err := fsys.MkdirAll(p.path, 0o750); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFile(t, fsys, p.path, "{}")
				p.wantGone = age >= retention
				if p.wantGone {
					want++
				}
			}
			ageFile(t, fsys, p.path, age, now)
			all = append(all, p)
		}

		got, err := s.Prune(now)
		if err != nil {
			t.Fatalf("seed %d: Prune error = %v", seed, err)
		}
		for _, p := range all {
			_, statErr := fsys.Stat(p.path)
			gone := errors.Is(statErr, os.ErrNotExist)
			if gone != p.wantGone {
				t.Fatalf("seed %d: %s (dir=%v 経過 %s) の消えた=%v, want %v", seed, p.path, p.dir, p.age, gone, p.wantGone)
			}
		}
		if got != want {
			t.Fatalf("seed %d: Prune = %d, want %d", seed, got, want)
		}
	}
}
