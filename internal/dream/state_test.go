package dream

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func TestDir_UnderStateDir(t *testing.T) {
	if got, want := Dir("/xdg/state/agents-daemon"), "/xdg/state/agents-daemon/dream"; got != want {
		t.Errorf("Dir() = %q; want %q", got, want)
	}
}

func TestResolveDate_explicit(t *testing.T) {
	if got, err := ResolveDate("2020-01-01"); err != nil || got != "2020-01-01" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestResolveDate_default(t *testing.T) {
	got, err := ResolveDate("")
	if err != nil || len(got) != len("2006-01-02") {
		t.Fatalf("unexpected date format: %q, %v", got, err)
	}
}

// ファイル名の一部になる日付は、YYYY-MM-DD の形の実在する日付だけを通す。
func TestResolveDate_rejectsNonDate(t *testing.T) {
	for _, d := range []string{"..", "/../x", "a/b", "2026-1-1", "2026-02-30", "2026-01-01/..", " 2026-01-01"} {
		if got, err := ResolveDate(d); err == nil {
			t.Errorf("ResolveDate(%q) = %q; want error", d, got)
		}
	}
}

// writeAged は fsys の dir/name を作り、mtime を now から age だけ戻す。
func writeAged(t *testing.T, fsys statefs.FS, dir, name string, now time.Time, age time.Duration) string {
	t.Helper()
	if err := fsys.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := afero.WriteFile(fsys, path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := now.Add(-age)
	if err := fsys.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPrune_RemovesOnlyExpiredFilesInEachDir(t *testing.T) {
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	fsys := statefsmem.New()
	root := "/dream"

	old := writeAged(t, fsys, filepath.Join(root, "harvest"), "2026-06-01.jsonl", now, retention+time.Hour)
	fresh := writeAged(t, fsys, filepath.Join(root, "harvest"), "2026-10-17.jsonl", now, time.Hour)
	oldCand := writeAged(t, fsys, filepath.Join(root, "candidates"), "p-2026-06-01.jsonl", now, retention+time.Hour)
	oldReplay := writeAged(t, fsys, filepath.Join(root, "replays"), "c-001.json", now, retention+time.Hour)
	oldVerdict := writeAged(t, fsys, filepath.Join(root, "verdicts"), "c-001.json", now, retention+time.Hour)
	// 直下の harvest-state.json と、対象外のサブディレクトリは古くても触らない。
	state := writeAged(t, fsys, root, "harvest-state.json", now, retention+time.Hour)
	other := writeAged(t, fsys, filepath.Join(root, "other"), "x.json", now, retention+time.Hour)

	removed, err := Prune(fsys, root, now)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if removed != 4 {
		t.Errorf("removed = %d; want 4", removed)
	}
	for _, p := range []string{old, oldCand, oldReplay, oldVerdict} {
		if _, err := fsys.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s が消えていない", p)
		}
	}
	for _, p := range []string{fresh, state, other} {
		if _, err := fsys.Stat(p); err != nil {
			t.Errorf("%s が消えた: %v", p, err)
		}
	}
}

func TestPrune_MissingDirsAreNotAnError(t *testing.T) {
	removed, err := Prune(statefsmem.New(), "/nope", time.Now())
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if removed != 0 {
		t.Errorf("removed = %d; want 0", removed)
	}
}
