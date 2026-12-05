package corpus

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// memDir はメモリ上の FS に空の memory ディレクトリを作る。
func memDir(t *testing.T) (afero.Fs, string) {
	t.Helper()
	fsys, dir := statefsmem.New(), "/memory"
	if err := fsys.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	return fsys, dir
}

// writeMemory は frontmatter + body の memory md を書き出す｡
func writeMemory(t *testing.T, fsys afero.Fs, dir, filename, frontmatter, body string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	content := "---\n" + frontmatter + "\n---\n\n" + body
	if err := afero.WriteFile(fsys, path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMemories_ReadsFrontmatterAndBody(t *testing.T) {
	fsys, dir := memDir(t)
	writeMemory(t, fsys, dir, "feedback_a.md",
		"name: feedback-a\ndescription: no PII in standup\nmetadata:\n  type: feedback",
		"# Body\n\n面接候補者の氏名・候補者ID は伏せる｡\n\n**How to apply:** standup で毎回適用｡\n")
	writeMemory(t, fsys, dir, "project_b.md",
		"name: project-b\ndescription: Neu role\nmetadata:\n  type: project",
		"内田は Data Layer TL｡\n")
	// MEMORY.md は index なので memory 本体ではない
	_ = afero.WriteFile(fsys, filepath.Join(dir, "MEMORY.md"), []byte("# index\n"), 0o644)

	mems, err := LoadMemories(fsys, dir)
	if err != nil {
		t.Fatalf("LoadMemories: %v", err)
	}
	if len(mems) != 2 {
		t.Fatalf("expected 2 memories (MEMORY.md excluded), got %d", len(mems))
	}
	// deterministic by filename
	if mems[0].Name != "feedback-a" || mems[1].Name != "project-b" {
		t.Errorf("unexpected order/names: %v", []string{mems[0].Name, mems[1].Name})
	}
	if mems[0].Type != "feedback" {
		t.Errorf("type = %q; want feedback", mems[0].Type)
	}
	if !strings.Contains(mems[0].Body, "候補者ID は伏せる") {
		t.Errorf("body missing content: %q", mems[0].Body)
	}
}

// memory ディレクトリ不在は「memory が 0 件」ではなく解決ミスの兆候なので、
// 空スライスで握り潰さずエラーにする｡
func TestLoadMemories_MissingDirIsError(t *testing.T) {
	_, err := LoadMemories(statefsmem.New(), "/nonexistent/dir")
	if err == nil {
		t.Fatal("expected error for missing memory dir, got nil")
	}
	if !strings.Contains(err.Error(), "/nonexistent/dir") {
		t.Errorf("error should name the resolved path, got %v", err)
	}
}

// 存在するが空のディレクトリは正常系 (memory をまだ書いていない project)｡
func TestLoadMemories_EmptyDirIsOK(t *testing.T) {
	mems, err := LoadMemories(memDir(t))
	if err != nil {
		t.Fatalf("empty dir should not error: %v", err)
	}
	if len(mems) != 0 {
		t.Errorf("expected 0 memories, got %d", len(mems))
	}
}

func TestSplitFrontmatter(t *testing.T) {
	content := "---\nname: x\ntype: feedback\n---\n\nBody line\nSecond\n"
	fm, body, err := splitFrontmatter(content)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fm, "name: x") {
		t.Errorf("frontmatter = %q", fm)
	}
	if strings.TrimSpace(body) != "Body line\nSecond" {
		t.Errorf("body = %q", body)
	}
}

func TestSplitFrontmatter_NoFrontmatter(t *testing.T) {
	content := "no frontmatter here\njust body\n"
	fm, body, err := splitFrontmatter(content)
	if err != nil {
		t.Fatal(err)
	}
	if fm != "" {
		t.Errorf("expected empty frontmatter, got %q", fm)
	}
	if body != content {
		t.Errorf("body should equal content when no frontmatter")
	}
}
