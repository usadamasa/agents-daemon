package sessionstate

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPrune(t *testing.T) {
	now := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)

	t.Run("保持期間を過ぎたものだけを消す", func(t *testing.T) {
		s := memStore()
		fsys := s.Context.FS

		// 利用上限 state は 24 時間。mktemp の残骸 (statusline が mv の前に殺されると残る)
		// も同じ規則で消える。
		fresh := filepath.Join(s.RateLimits.Dir, "fresh.json")
		stale := filepath.Join(s.RateLimits.Dir, "stale.json")
		leftover := filepath.Join(s.RateLimits.Dir, ".rate-limits.XXXX")
		writeFile(t, fsys, fresh, "{}")
		writeFile(t, fsys, stale, "{}")
		writeFile(t, fsys, leftover, "{}")
		ageFile(t, fsys, stale, 25*time.Hour, now)
		ageFile(t, fsys, leftover, 25*time.Hour, now)

		// context は 7 日。24 時間では消えないことが利用上限との差になる。
		keep := filepath.Join(s.Context.Dir, "recent.json")
		drop := filepath.Join(s.Context.Dir, "old.json")
		writeFile(t, fsys, keep, "{}")
		writeFile(t, fsys, drop, "{}")
		ageFile(t, fsys, keep, 48*time.Hour, now)
		ageFile(t, fsys, drop, 8*24*time.Hour, now)

		rateLimits, contexts, err := s.Prune(now)
		if err != nil {
			t.Fatalf("Prune() error = %v", err)
		}
		if rateLimits != 2 {
			t.Errorf("rateLimits = %d, want 2 (古い state と mktemp の残骸)", rateLimits)
		}
		if contexts != 1 {
			t.Errorf("contexts = %d, want 1", contexts)
		}
		for _, path := range []string{fresh, keep} {
			if _, err := fsys.Stat(path); err != nil {
				t.Errorf("保持期間内の %s が消えている", filepath.Base(path))
			}
		}
		for _, path := range []string{stale, leftover, drop} {
			if _, err := fsys.Stat(path); err == nil {
				t.Errorf("保持期間を過ぎた %s が残っている", filepath.Base(path))
			}
		}
	})

	t.Run("サブディレクトリは触らない", func(t *testing.T) {
		s := memStore()
		fsys := s.RateLimits.FS
		sub := filepath.Join(s.RateLimits.Dir, "sub")
		if err := fsys.MkdirAll(sub, 0o750); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		ageFile(t, fsys, sub, 25*time.Hour, now)

		if _, _, err := s.Prune(now); err != nil {
			t.Fatalf("Prune() error = %v", err)
		}
		if _, err := fsys.Stat(sub); err != nil {
			t.Error("サブディレクトリが消えている")
		}
	})

	t.Run("ディレクトリが無ければ何もしない", func(t *testing.T) {
		s := memStore()
		rateLimits, contexts, err := s.Prune(now)
		if err != nil || rateLimits != 0 || contexts != 0 {
			t.Errorf("Prune() = %d, %d, %v, want 0, 0, nil", rateLimits, contexts, err)
		}
	})

	t.Run("ゼロ値の Store は何もしない", func(t *testing.T) {
		rateLimits, contexts, err := Store{}.Prune(now)
		if err != nil || rateLimits != 0 || contexts != 0 {
			t.Errorf("Prune() = %d, %d, %v, want 0, 0, nil", rateLimits, contexts, err)
		}
	})
}
