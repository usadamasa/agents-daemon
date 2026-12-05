package harvest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream/policy"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func TestRun_PrunesExpiredStateBeforeWriting(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	harvestDir := filepath.Join(stateDir, "harvest")
	if err := fsys.MkdirAll(harvestDir, 0o750); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(harvestDir, "2020-01-01.jsonl")
	if err := afero.WriteFile(fsys, old, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-400 * 24 * time.Hour)
	if err := fsys.Chtimes(old, ts, ts); err != nil {
		t.Fatal(err)
	}

	// projects が空でも Run は成功し、掃除と state の保存だけが起きる。
	sum, err := Run(Opts{FS: fsys, ProjectsDir: t.TempDir(), StateDir: stateDir, Days: 14})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 返り値は --verbose が出すサマリと同じ数 (--json が出す)。
	if sum.Pruned != 1 || sum.Harvested != 0 || sum.Out != harvestDir {
		t.Errorf("summary = %+v, want pruned=1 harvested=0 out=%s", sum, harvestDir)
	}
	if _, err := fsys.Stat(old); !os.IsNotExist(err) {
		t.Errorf("保持期間を過ぎた %s が残っている", old)
	}
	if _, err := fsys.Stat(filepath.Join(stateDir, stateFileName)); err != nil {
		t.Errorf("harvest-state.json が書かれていない: %v", err)
	}
}

// 規約の PII 規則が組めないときは、伏せずに書き出さず止まる。
func TestRun_RejectsBadPIIRule(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	_, err := Run(Opts{
		FS: fsys, ProjectsDir: t.TempDir(), StateDir: stateDir, Days: 14,
		PII: []policy.PIIRule{{Name: "x", Pattern: "(", Replacement: "[X]"}},
	})
	if err == nil {
		t.Fatal("want error")
	}
	if _, err := fsys.Stat(filepath.Join(stateDir, stateFileName)); !os.IsNotExist(err) {
		t.Errorf("state must not be written on a bad rule: %v", err)
	}
}

func TestRun_RequiresStateDir(t *testing.T) {
	if _, err := Run(Opts{FS: statefsmem.New(), ProjectsDir: t.TempDir()}); err == nil {
		t.Fatal("StateDir 未指定で Run が成功した; 呼び出し側の解決漏れを拾うべき")
	}
}

// --projects-dir が無ければ Claude Code の設定ディレクトリの projects を走査する。
func TestRun_ResolvesProjectsDirFromClaudeDir(t *testing.T) {
	claudeDir := t.TempDir()
	projDir := filepath.Join(claudeDir, "projects", "-Users-x-workspace")
	if err := os.MkdirAll(projDir, 0o750); err != nil {
		t.Fatal(err)
	}
	writeJSONLTest(t, projDir, "sess1.jsonl", []string{
		normalUserLine("sess1", "2026-07-19T10:00:00+09:00", "スタンドアップやって"),
	})

	sum, err := Run(Opts{FS: statefsmem.New(), ClaudeDir: claudeDir, StateDir: "/state", Days: 14})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sum.Harvested != 1 {
		t.Errorf("summary = %+v; want harvested=1", sum)
	}
}
