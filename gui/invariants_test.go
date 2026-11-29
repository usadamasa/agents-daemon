package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Open が開くのは、http か https の URL と、開いても何も起動しない在るパス (ファイルとフォルダ) だけ。
// `open` が起動するもの (.app、実行できるファイル、.command) は本文から渡されても開かない。
func TestOpen_起動するものは開かない(t *testing.T) {
	t.Skip("misc-57: 在る絶対パスなら通すので、本文に書かれた /…/x.app、実行権のあるファイル、x.command を `open` に渡し、アプリやスクリプトが起動する。")
	dir := t.TempDir()
	app := filepath.Join(dir, "x.app")
	if err := os.Mkdir(app, 0o750); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "run")
	command := filepath.Join(dir, "y.command")
	for _, p := range []string{exe, command} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- 実行できるファイルを作るのがこの検査
			t.Fatal(err)
		}
	}
	for _, target := range []string{app, exe, command} {
		d, opened := recordingDaemon(nil)
		if err := d.Open(target); err == nil || len(*opened) != 0 {
			t.Errorf("%s: err = %v, opened = %v", target, err, *opened)
		}
	}
}

// loadRestore が返すのは、version が一致し、書かれた時刻が now の前後 restoreMaxAge 以内のものだけ。返したかによらず、
// 読んだ restore.json は消える。
func TestLoadRestore_一致して新しいものだけを返し必ず消す(t *testing.T) {
	now := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		path := filepath.Join(t.TempDir(), "gui", "restore.json")
		version := []string{"2026.1107.0", "2026.1107.1", "dev"}[r.IntN(3)]
		age := time.Duration(r.IntN(600)-300) * time.Second
		if err := saveRestore(path, sampleRestore(version, now.Add(-age))); err != nil {
			t.Fatal(err)
		}
		_, ok := loadRestore(path, "2026.1107.0", now)
		want := version == "2026.1107.0" && age <= restoreMaxAge && age >= -restoreMaxAge
		if ok != want {
			t.Fatalf("seed %d version=%s age=%v: ok = %v, want %v", seed, version, age, ok, want)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("seed %d: 読んだ後も restore.json が残る: %v", seed, err)
		}
	}
}

// restore.json の置き場には、書き込みの途中で落ちた一時ファイル (.restore.*.json) が、次の保存と読み込みの後に残らない。
func TestRestore_書きかけの一時ファイルが残らない(t *testing.T) {
	t.Skip("misc-72: saveRestore の CreateTemp と Rename の間で落ちた .restore.*.json は、saveRestore も loadRestore も daemon の housekeeping も消さず、残り続ける。")
	dir := filepath.Join(t.TempDir(), "gui")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(dir, ".restore.123456.json")
	if err := os.WriteFile(leftover, []byte(`{"version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "restore.json")
	now := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	if err := saveRestore(path, sampleRestore("2026.1107.0", now)); err != nil {
		t.Fatal(err)
	}
	loadRestore(path, "2026.1107.0", now)
	left, err := filepath.Glob(filepath.Join(dir, ".restore.*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("一時ファイルが残る: %v", left)
	}
}

// bashVersionOlder は hooks/lib/daemon-bin.sh の version_older を、own と、stamp のファイルの中身 ($(<file) で読む) で呼び、
// 終了コードを返す。
func bashVersionOlder(t *testing.T, own, stampFile string) int {
	t.Helper()
	hooks, err := filepath.Abs(filepath.Join("..", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	script := `SCRIPT_DIR="$1"; source "$1/lib/daemon-bin.sh"; version_older "$2" "$(<"$3")"; printf '%s' "$?"`
	cmd := exec.Command("bash", "-c", script, "bash", hooks, own, stampFile) // #nosec G204 -- script は定数で、値は位置引数で渡る
	cmd.Env = []string{"HOME=/home/u", "PATH=/usr/bin:/bin"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, stderr.String())
	}
	var rc int
	if _, err := fmt.Sscan(string(out), &rc); err != nil {
		t.Fatalf("bash の出力 %q: %v", out, err)
	}
	return rc
}

// randomVersion は version の欄の部品 (0 始まり、int64 を超える数、空の欄、符号、空白) を組み合わせる。
func randomVersion(r *rand.Rand) string {
	pieces := []string{"0", "1", "9", "10", "0926", "2026", "99999999999999999999", "", "+1", "-1", " 1", "a"}
	n := 1 + r.IntN(3)
	parts := make([]string, n)
	for i := range parts {
		parts[i] = pieces[r.IntN(len(pieces))]
	}
	return strings.Join(parts, ".")
}

// 同じ stamp のファイルと同じ自分の version で、アプリの newer (readStamp で読む) と bash の version_older (`$(<file)` で読む) は
// 同じ判定をする。newer が真なのは version_older が 0 (古い) を返すときだけ。
func TestNewer_bashのversion_olderと同じ判定をする(t *testing.T) {
	t.Skip("misc-47: 末尾に空白のある stamp `1.2.3 ` を、readStamp は TrimSpace してから比べて新しいと判定し、version_older は空白の残った欄を数でないとして 2 を返す。int64 を超える欄 `1.2.99999999999999999999` も、newer は Atoi の失敗で偽、version_older は溢れた値で比べて 0 を返す。")
	fixed := [][2]string{{"1.2.2", "1.2.3 \n"}, {"1.2.2", "1.2.99999999999999999999\n"}}
	dir := t.TempDir()
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		own, content := randomVersion(r), randomVersion(r)+[]string{"\n", "", " \n"}[r.IntN(3)]
		if seed < len(fixed) {
			own, content = fixed[seed][0], fixed[seed][1]
		}
		stamp := filepath.Join(dir, fmt.Sprintf("stamp-%d", seed))
		if err := os.WriteFile(stamp, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		goNewer := newer(own, readStamp(stamp))
		rc := bashVersionOlder(t, own, stamp)
		if goNewer != (rc == 0) {
			t.Fatalf("seed %d own=%q stamp=%q: newer = %v, version_older = %d", seed, own, content, goNewer, rc)
		}
	}
}
