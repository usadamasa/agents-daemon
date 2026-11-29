package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDaemonBinFollowsXDGCacheHome(t *testing.T) {
	for _, c := range []struct{ home, cache, want string }{
		{"/home/u", "", "/home/u/.cache/agents-daemon/bin/agents-daemon"},
		{"/home/u", "/x/cache", "/x/cache/agents-daemon/bin/agents-daemon"},
		// 空白だけの値と相対パスは未設定として扱う。
		{"/home/u", " ", "/home/u/.cache/agents-daemon/bin/agents-daemon"},
		{"/home/u", "rel/cache", "/home/u/.cache/agents-daemon/bin/agents-daemon"},
		// HOME が無くても XDG_CACHE_HOME が使えれば決まる。
		{"", "/x/cache", "/x/cache/agents-daemon/bin/agents-daemon"},
	} {
		t.Setenv("HOME", c.home)
		t.Setenv("XDG_CACHE_HOME", c.cache)
		if got, err := daemonBin(); err != nil || got != c.want {
			t.Errorf("HOME=%q XDG_CACHE_HOME=%q: (%q, %v), want %q", c.home, c.cache, got, err, c.want)
		}
	}
}

// HOME が空か相対パスで XDG の値も使えなければ、置き場は相対パスにならず失敗になる。
func TestPlacesFailWithoutHome(t *testing.T) {
	for _, home := range []string{"", "rel"} {
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", " ")
		t.Setenv("XDG_STATE_HOME", "rel")
		for name, f := range map[string]func() (string, error){
			"daemonBin": daemonBin, "stampPath": stampPath, "appPath": appPath, "restorePath": restorePath,
		} {
			if got, err := f(); err == nil {
				t.Errorf("HOME=%q: %s = %q, want error", home, name, got)
			}
		}
	}
}

// fakeBin は stdin をそのまま stdout に写し、FAKE_EXIT が非 0 なら stderr に理由を書いて落ちるスクリプト。
func fakeBin(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agents-daemon")
	script := "#!/bin/sh\nprintf 'args=%s ' \"$*\"\ncat\nif [ -n \"$FAKE_EXIT\" ]; then echo broken >&2; exit \"$FAKE_EXIT\"; fi\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDepsPassesStdinAndReturnsStdout(t *testing.T) {
	d := &Daemon{bin: fakeBin(t)}
	out, err := d.Deps()
	if err != nil {
		t.Fatal(err)
	}
	if out != "args=deps {}" {
		t.Fatalf("stdout: %q", out)
	}
}

func TestDepsReportsStderrOnFailure(t *testing.T) {
	t.Setenv("FAKE_EXIT", "3")
	d := &Daemon{bin: fakeBin(t)}
	_, err := d.Deps()
	if err == nil {
		t.Fatal("exit 3 なのに err が nil")
	}
	if !strings.Contains(err.Error(), "broken") {
		t.Fatalf("stderr が err に無い: %v", err)
	}
}

func TestDepsReportsMissingBinary(t *testing.T) {
	d := &Daemon{bin: filepath.Join(t.TempDir(), "missing")}
	_, err := d.Deps()
	if err == nil {
		t.Fatal("バイナリが無いのに err が nil")
	}
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) && !strings.Contains(err.Error(), "missing") {
		t.Fatalf("バイナリの置き場が err に無い: %v", err)
	}
}
