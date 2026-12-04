package statusline

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/protocol"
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

// writeDaemonStatus は state に daemon の PID ファイルと status.json を書く。pidFile と snapPID は別に渡し、
// 止まった daemon の残した status.json を作れるようにする。
func writeDaemonStatus(t *testing.T, p apppath.Paths, pidFile, snapPID int, panes []daemonstate.PaneStatus) {
	t.Helper()
	if err := os.MkdirAll(p.StateDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	if pidFile != 0 {
		if err := daemonstate.WritePIDFile(p.PIDFile(), pidFile); err != nil {
			t.Fatal(err)
		}
	}
	if err := daemonstate.WriteStatusSnapshot(p.StatusFile(), snapPID, "rex", renderNow, renderNow, panes); err != nil {
		t.Fatal(err)
	}
}

func rexPane(block, windowLabel string) daemonstate.PaneStatus {
	return daemonstate.PaneStatus{
		PaneID: block,
		Rex:    &protocol.RexPlacement{SessionID: "session:1", SessionLabel: "shared", WindowID: "window:" + block, WindowLabel: windowLabel},
	}
}

func TestRun_タブ名はstatus_jsonの自分のpaneから引く(t *testing.T) {
	me := os.Getpid()
	panes := []daemonstate.PaneStatus{rexPane("block:other", "other-tab"), rexPane("block:me", "my-tab")}
	run := func(t *testing.T, p apppath.Paths, block string) string {
		t.Helper()
		env := map[string]string{"COLUMNS": "160", "HOME": t.TempDir(), "REX_BLOCK": block}
		stdin := statuslineJSON(t, map[string]any{"model": map[string]any{"display_name": "Opus"}, "session_name": "fix-login"})
		out, err := Run(strings.NewReader(string(stdin)), p, func(k string) string { return env[k] }, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		return lines(out)[0]
	}
	newPaths := func(t *testing.T) apppath.Paths {
		home := t.TempDir()
		return apppath.New(home, filepath.Join(home, "state"), "")
	}

	t.Run("動いている daemon の status.json から自分の block のタブ名を出す", func(t *testing.T) {
		p := newPaths(t)
		writeDaemonStatus(t, p, me, me, panes)
		first := run(t, p, "block:me")
		if !strings.Contains(first, "🪟 my-tab") || strings.Contains(first, "other-tab") {
			t.Errorf("自分のタブ名だけを出していない: %q", first)
		}
		if !strings.Contains(first, "💬 fix-login") {
			t.Errorf("セッション名が無い: %q", first)
		}
	})
	t.Run("rex の外 (REX_BLOCK が無い) では出さない", func(t *testing.T) {
		p := newPaths(t)
		writeDaemonStatus(t, p, me, me, panes)
		if first := run(t, p, ""); strings.Contains(first, "🪟") {
			t.Errorf("rex の外でタブ名を出した: %q", first)
		}
	})
	t.Run("daemon が動いていなければ出さない", func(t *testing.T) {
		p := newPaths(t)
		writeDaemonStatus(t, p, 0, me, panes)
		if first := run(t, p, "block:me"); strings.Contains(first, "🪟") {
			t.Errorf("PID ファイルが無いのにタブ名を出した: %q", first)
		}
	})
	t.Run("前の daemon が残した status.json は読まない", func(t *testing.T) {
		p := newPaths(t)
		writeDaemonStatus(t, p, me, me+1, panes)
		if first := run(t, p, "block:me"); strings.Contains(first, "🪟") {
			t.Errorf("別の daemon の status.json からタブ名を出した: %q", first)
		}
	})
	t.Run("自分の block が status.json に無ければ出さない", func(t *testing.T) {
		p := newPaths(t)
		writeDaemonStatus(t, p, me, me, panes)
		if first := run(t, p, "block:unknown"); strings.Contains(first, "🪟") {
			t.Errorf("知らない block でタブ名を出した: %q", first)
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
