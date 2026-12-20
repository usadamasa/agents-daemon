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

		// context は 7 日。一時ファイルの残骸も同じ規則で消える。
		keep := filepath.Join(s.Context.Dir, "recent.json")
		drop := filepath.Join(s.Context.Dir, "old.json")
		leftover := filepath.Join(s.Context.Dir, ".context.XXXX")
		for _, path := range []string{keep, drop, leftover} {
			writeFile(t, fsys, path, "{}")
		}
		ageFile(t, fsys, keep, 48*time.Hour, now)
		ageFile(t, fsys, drop, 8*24*time.Hour, now)
		ageFile(t, fsys, leftover, 8*24*time.Hour, now)

		removed, err := s.Prune(now)
		if err != nil {
			t.Fatalf("Prune() error = %v", err)
		}
		if removed != 2 {
			t.Errorf("Prune() = %d, want 2 (古い state と一時ファイルの残骸)", removed)
		}
		if _, err := fsys.Stat(keep); err != nil {
			t.Errorf("保持期間内の %s が消えている", filepath.Base(keep))
		}
		for _, path := range []string{drop, leftover} {
			if _, err := fsys.Stat(path); err == nil {
				t.Errorf("保持期間を過ぎた %s が残っている", filepath.Base(path))
			}
		}
	})

	t.Run("サブディレクトリは触らない", func(t *testing.T) {
		s := memStore()
		fsys := s.Context.FS
		sub := filepath.Join(s.Context.Dir, "sub")
		if err := fsys.MkdirAll(sub, 0o750); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		ageFile(t, fsys, sub, 8*24*time.Hour, now)

		if _, err := s.Prune(now); err != nil {
			t.Fatalf("Prune() error = %v", err)
		}
		if _, err := fsys.Stat(sub); err != nil {
			t.Error("サブディレクトリが消えている")
		}
	})

	t.Run("ディレクトリが無ければ何もしない", func(t *testing.T) {
		if removed, err := memStore().Prune(now); err != nil || removed != 0 {
			t.Errorf("Prune() = %d, %v, want 0, nil", removed, err)
		}
	})

	t.Run("ゼロ値の Store は何もしない", func(t *testing.T) {
		if removed, err := (Store{}).Prune(now); err != nil || removed != 0 {
			t.Errorf("Prune() = %d, %v, want 0, nil", removed, err)
		}
	})
}
