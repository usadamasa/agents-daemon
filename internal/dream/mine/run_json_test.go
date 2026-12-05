package mine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// Run は --verbose が出すサマリと同じ数を Summary で返す (--json が出す)。材料が空なら候補も 0。
func TestRun_ReturnsSummary(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	if err := fsys.MkdirAll("/mem", 0o750); err != nil {
		t.Fatal(err)
	}
	sum, err := Run(Opts{
		FS:         fsys,
		Project:    "-tmp-proj",
		StateDir:   stateDir,
		HarvestDir: "/harvest",
		MemoryDir:  "/mem",
		SkillsDir:  t.TempDir(),
		Date:       "2026-10-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Project != "-tmp-proj" || sum.Candidates != 0 || sum.Out != candidates.Path(stateDir, "-tmp-proj", "2026-10-31") {
		t.Errorf("summary = %+v", sum)
	}
}

// 規約の skillDirs は既定の置き場の後に走査し、規約の接頭辞で memory 名と結ぶ。
func TestRun_UsesPolicySkillDirsAndPrefixes(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	if _, err := record.Write(fsys, stateDir, []record.Record{
		{SessionID: "s1", CWDProject: "-tmp-proj", SkillsInvoked: []string{"team-notes"}, NMessages: 2},
	}); err != nil {
		t.Fatal(err)
	}
	extra := t.TempDir()
	writeTestFile(t, filepath.Join(extra, "team-notes", "SKILL.md"), "# team-notes\n\nメモの書き方\n")
	memDir := "/mem"
	writeMemFile(t, fsys, filepath.Join(memDir, "feedback_notes.md"),
		"---\nname: feedback-notes-style\ndescription: notes の書き方\nmetadata:\n  type: feedback\n---\n\n見出しは短くする\n")

	sum, err := Run(Opts{
		FS:                fsys,
		Project:           "-tmp-proj",
		StateDir:          stateDir,
		MemoryDir:         memDir,
		SkillsDir:         t.TempDir(),
		ExtraSkillDirs:    []string{extra},
		SkillNamePrefixes: []string{"team"},
		Date:              "2026-10-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Skills != 1 || sum.Candidates != 1 || sum.Unhomed != 0 {
		t.Errorf("summary = %+v; want the policy skill loaded and the memory associated", sum)
	}
}

// --skills-dir と --memory-dir が無ければ、Claude Code の設定ディレクトリの skills と projects/<project>/memory を読む。
func TestRun_ResolvesSkillsAndMemoryFromClaudeDir(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	if _, err := record.Write(fsys, stateDir, []record.Record{
		{SessionID: "s1", CWDProject: "-tmp-proj", SkillsInvoked: []string{"notes"}, NMessages: 2},
	}); err != nil {
		t.Fatal(err)
	}
	// skill は OS から、memory は FS から読むので、同じ設定ディレクトリのパスへそれぞれ置く。
	claudeDir := t.TempDir()
	writeTestFile(t, filepath.Join(claudeDir, "skills", "notes", "SKILL.md"), "# notes\n\nメモの書き方\n")
	writeMemFile(t, fsys, filepath.Join(claudeDir, "projects", "-tmp-proj", "memory", "feedback_notes.md"),
		"---\nname: feedback-notes-style\ndescription: notes の書き方\nmetadata:\n  type: feedback\n---\n\n見出しは短くする\n")

	sum, err := Run(Opts{FS: fsys, Project: "-tmp-proj", StateDir: stateDir, ClaudeDir: claudeDir, Date: "2026-10-31"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Skills != 1 || sum.Memories != 1 {
		t.Errorf("summary = %+v; want the skill and the memory under the Claude Code config dir", sum)
	}
}

// writeTestFile は OS の path へ書く。skill は OS から読むので、skill の置き場はこれで作る。
func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeMemFile は fsys の path へ書く。memory と harvest は Opts.FS から読むので、それらはこれで置く。
func writeMemFile(t *testing.T, fsys statefs.FS, path, body string) {
	t.Helper()
	if err := fsys.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := afero.WriteFile(fsys, path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
