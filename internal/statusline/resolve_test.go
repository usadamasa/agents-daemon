package statusline

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// initRepo は空リポジトリを 1 コミット済みで作る (branch 検証の前提)。
func initRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestGitBranch(t *testing.T) {
	t.Run("リポジトリでは branch 名", func(t *testing.T) {
		repo := filepath.Join(t.TempDir(), "repo")
		initRepo(t, repo)
		if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "-b", "feature-x").CombinedOutput(); err != nil {
			t.Fatalf("checkout: %v\n%s", err, out)
		}
		if got := gitBranch(repo); got != "feature-x" {
			t.Errorf("GitBranch() = %q, want feature-x", got)
		}
	})
	t.Run("detached なら (detached)", func(t *testing.T) {
		repo := filepath.Join(t.TempDir(), "repo")
		initRepo(t, repo)
		if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "--detach").CombinedOutput(); err != nil {
			t.Fatalf("checkout: %v\n%s", err, out)
		}
		if got := gitBranch(repo); got != "(detached)" {
			t.Errorf("GitBranch() = %q, want (detached)", got)
		}
	})
	t.Run("git 管理外と空のパスは空", func(t *testing.T) {
		if got := gitBranch(t.TempDir()); got != "" {
			t.Errorf("GitBranch(非 git) = %q, want empty", got)
		}
		if got := gitBranch(""); got != "" {
			t.Errorf("GitBranch(\"\") = %q, want empty", got)
		}
	})
}

func TestProjectBranch(t *testing.T) {
	// 起動元が git 管理外でも 🏠 は出すので、branch の欄は (detached) で埋める。
	if got := projectBranch(t.TempDir()); got != "(detached)" {
		t.Errorf("ProjectBranch(非 git) = %q, want (detached)", got)
	}
}

// writeRegistry は Claude Code の設定ディレクトリの sessions/<pid>.json に登録簿の 1 件を書く。
func writeRegistry(t *testing.T, claudeDir string, pid int, sessionID, name string) {
	t.Helper()
	dir := filepath.Join(claudeDir, "sessions")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	data := fmt.Appendf(nil, `{"pid": %d, "sessionId": %q, "name": %q, "nameSource": "derived"}`, pid, sessionID, name)
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pid)), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// deadPID は終わった子 process の pid。登録簿に残ったファイルの持ち主として使う。
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestRun_ListAgentsの名前は登録簿の自分のsession_idから引く(t *testing.T) {
	me := os.Getpid()
	run := func(t *testing.T, claudeDir, columns string) string {
		t.Helper()
		home := "/home"
		p := apppath.New(home, filepath.Join(home, "state"), "")
		env := map[string]string{"COLUMNS": columns, "HOME": home}
		stdin := statuslineJSON(t, map[string]any{"model": map[string]any{"display_name": "Opus"}, "session_id": "sess-me"})
		out, err := Run(strings.NewReader(string(stdin)), statefsmem.New(), p, claudeDir, func(k string) string { return env[k] }, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		return lines(out)[0]
	}

	t.Run("自分の session_id の名前だけを出す", func(t *testing.T) {
		dir := t.TempDir()
		writeRegistry(t, dir, me, "sess-me", "agents-daemon-0f")
		writeRegistry(t, dir, me+1, "sess-other", "workspace-47")
		first := run(t, dir, "160")
		if !strings.Contains(first, peerMark+" agents-daemon-0f") || strings.Contains(first, "workspace-47") {
			t.Errorf("自分の名前だけを出していない: %q", first)
		}
	})
	t.Run("終わった process の登録簿は読まない", func(t *testing.T) {
		dir := t.TempDir()
		writeRegistry(t, dir, deadPID(t), "sess-me", "stale-name")
		if first := run(t, dir, "160"); strings.Contains(first, peerMark) {
			t.Errorf("終わった process の名前を出した: %q", first)
		}
	})
	t.Run("登録簿に自分が無ければ出さない", func(t *testing.T) {
		dir := t.TempDir()
		writeRegistry(t, dir, me, "sess-other", "workspace-47")
		if first := run(t, dir, "160"); strings.Contains(first, peerMark) {
			t.Errorf("登録簿に無いのに名前を出した: %q", first)
		}
	})
	t.Run("設定ディレクトリが分からなければ出さない", func(t *testing.T) {
		if first := run(t, "", "160"); strings.Contains(first, peerMark) {
			t.Errorf("設定ディレクトリが無いのに名前を出した: %q", first)
		}
	})
}

func TestOutsideProject(t *testing.T) {
	tests := []struct {
		cur, project string
		want         bool
	}{
		{"/w/proj", "/w/proj", false},
		{"/w/proj/sub", "/w/proj", false},
		{"/w/away", "/w/proj", true},
		{"/w/foobar", "/w/foo", true},
		{"/w/proj", "", false},
		{"", "/w/proj", false},
	}
	for _, tc := range tests {
		if got := outsideProject(tc.cur, tc.project); got != tc.want {
			t.Errorf("OutsideProject(%q, %q) = %v, want %v", tc.cur, tc.project, got, tc.want)
		}
	}
}
