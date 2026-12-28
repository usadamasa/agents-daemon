package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// root には全サブコマンドが載る。名前を変えると hook や skill、mod の呼び出しが黙って壊れる。
func TestRootCmd_registersAllCommands(t *testing.T) {
	var names []string
	for _, c := range newRootCmd().Commands() {
		names = append(names, c.Name())
	}
	want := []string{
		"daemon", "deps", "doctor", "dream", "edge", "event-log", "focus", "handoffs", "ingest-statusline", "ingest-task",
		"ingest-work", "logs", "park", "peers", "spawn", "spawned-session", "status", "statusline", "stop", "tab-label", "task", "tell", "update",
		"version", "work",
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("commands = %v, want %v", names, want)
	}
	if sub, _, err := newRootCmd().Find([]string{"dream", "harvest"}); err != nil || sub.Name() != "harvest" {
		t.Errorf("Find(dream harvest) = %v, %v", sub, err)
	}
}

// stampedExecutable は実行ファイルを一時ディレクトリの agents-daemon に差し替え、stamp が空でなければ隣の
// agents-daemon.version に書く (hooks/build-daemon.sh がバイナリの後に置く stamp と同じ場所)。
func stampedExecutable(t *testing.T, stamp string) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "agents-daemon")
	if stamp != "" {
		if err := os.WriteFile(exe+".version", []byte(stamp), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	saved := executable
	t.Cleanup(func() { executable = saved })
	executable = func() (string, error) { return exe, nil }
}

// version と --version は、実行ファイルの隣の stamp に書かれた plugin の version だけを 1 行で出す (hooks/build-daemon.sh)。
// stamp の無いバイナリ、空の stamp のバイナリは dev を名乗る。
func TestRootCmd_version(t *testing.T) {
	for _, tt := range []struct{ stamp, want string }{
		{"2026.1025.0\n", "2026.1025.0\n"}, {"", "dev\n"}, {" \n", "dev\n"},
	} {
		stampedExecutable(t, tt.stamp)
		for _, args := range [][]string{{"version"}, {"--version"}} {
			root := newRootCmd()
			var stdout bytes.Buffer
			root.SetOut(&stdout)
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(args)
			if err := root.Execute(); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			if stdout.String() != tt.want {
				t.Errorf("%v (stamp=%q) = %q, want %q", args, tt.stamp, stdout.String(), tt.want)
			}
		}
	}
}

// 実行ファイルのパスが分からなければ dev を名乗る。
func TestVersion_unknownExecutable(t *testing.T) {
	saved := executable
	t.Cleanup(func() { executable = saved })
	executable = func() (string, error) { return "", errors.New("no executable") }
	if got := version(); got != "dev" {
		t.Errorf("version() = %q, want dev", got)
	}
}

// error は main が 1 行だけ stderr に出す。cobra にも出させると、detach 起動した daemon の stderr (daemon.log) に
// 同じ文が 2 行残る。
func TestRootCmd_doesNotPrintErrorsItself(t *testing.T) {
	root := newRootCmd()
	var stderr bytes.Buffer
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&stderr)
	root.SetArgs([]string{"--json", "update"})
	if err := root.Execute(); err == nil {
		t.Fatal("Execute() error = nil, want error")
	}
	if stderr.Len() != 0 {
		t.Errorf("cobra が stderr に書いた: %q (main が 1 回出すので cobra は黙る)", stderr.String())
	}
}

// --json は root のグローバルオプションで、既定で全コマンドに効く。stdout を Claude Code や mod が読む hook 用の
// コマンドと、子プロセスの出力を流すだけの update は Unsupported を宣言して error にする。
// 新しいコマンドはこの表に足すまで落ちる (既定が対応なので、JSON を出し忘れたまま黙って通さない)。
func TestRootCmd_jsonFlag(t *testing.T) {
	unsupported := map[string]bool{
		"agents-daemon event-log":         true,
		"agents-daemon ingest-statusline": true,
		"agents-daemon ingest-task":       true,
		"agents-daemon ingest-work":       true,
		"agents-daemon statusline":        true,
		"agents-daemon update":            true,
	}
	supported := map[string]bool{
		"agents-daemon daemon":                true,
		"agents-daemon deps":                  true,
		"agents-daemon doctor":                true,
		"agents-daemon dream adopt":           true,
		"agents-daemon dream check":           true,
		"agents-daemon dream forget":          true,
		"agents-daemon dream harvest":         true,
		"agents-daemon dream mine":            true,
		"agents-daemon dream policy":          true,
		"agents-daemon dream stage":           true,
		"agents-daemon edge add":              true,
		"agents-daemon edge list":             true,
		"agents-daemon edge rm":               true,
		"agents-daemon focus":                 true,
		"agents-daemon logs":                  true,
		"agents-daemon park add":              true,
		"agents-daemon park adopt":            true,
		"agents-daemon park discard":          true,
		"agents-daemon park hand":             true,
		"agents-daemon park list":             true,
		"agents-daemon park release":          true,
		"agents-daemon park set":              true,
		"agents-daemon park take":             true,
		"agents-daemon park withdraw":         true,
		"agents-daemon handoffs":              true,
		"agents-daemon peers":                 true,
		"agents-daemon spawn":                 true,
		"agents-daemon spawned-session close": true,
		"agents-daemon spawned-session mark":  true,
		"agents-daemon status":                true,
		"agents-daemon stop":                  true,
		"agents-daemon tab-label":             true,
		"agents-daemon task dismiss":          true,
		"agents-daemon tell":                  true,
		"agents-daemon version":               true,
		"agents-daemon work get":              true,
		"agents-daemon work set":              true,
	}
	var leaves []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if !c.HasSubCommands() {
			leaves = append(leaves, c.CommandPath())
		}
		for _, sub := range c.Commands() {
			if sub.Name() != "help" && sub.Name() != "completion" {
				walk(sub)
			}
		}
	}
	walk(newRootCmd())
	slices.Sort(leaves)
	var want []string
	for path := range unsupported {
		want = append(want, path)
	}
	for path := range supported {
		want = append(want, path)
	}
	slices.Sort(want)
	if !slices.Equal(leaves, want) {
		t.Fatalf("leaf commands = %v, want %v (--json の対応を決めて表に足す)", leaves, want)
	}

	for _, path := range leaves {
		args := append([]string{"--json"}, strings.Fields(path)[1:]...)
		sub, _, err := newRootCmd().Find(args[1:])
		if err != nil {
			t.Fatalf("Find(%v): %v", args[1:], err)
		}
		if got := rejectsJSON(sub); got != unsupported[path] {
			t.Errorf("%s: --json を拒むか = %v, want %v", path, got, unsupported[path])
		}
	}
	for path := range unsupported {
		root := newRootCmd()
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		root.SetArgs(append([]string{"--json"}, strings.Fields(path)[1:]...))
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--json") {
			t.Errorf("--json %s: error = %v, want --json に対応していない error", path, err)
		}
	}
}

// rejectsJSON は cmd かその親に Unsupported の宣言があるかを返す。
func rejectsJSON(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Annotations["jsonflag.unsupported"] == "true" {
			return true
		}
	}
	return false
}

// version の --json は {"version": ...} を出す。
func TestRootCmd_versionJSON(t *testing.T) {
	stampedExecutable(t, "2026.1031.0\n")
	root := newRootCmd()
	var stdout bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"--json", "version"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.Version != "2026.1031.0" {
		t.Errorf("--json version = %q (%v), want {\"version\": \"2026.1031.0\"}", stdout.String(), err)
	}
}
