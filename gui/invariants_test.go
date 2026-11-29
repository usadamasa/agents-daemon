package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Open が開くのは、http か https の URL と、開いても何も起動しない在るパス (ファイルとフォルダ) だけ。
// `open` が起動するもの (.app、実行できるファイル、.command) は本文から渡されても開かない。
func TestOpen_起動するものは開かない(t *testing.T) {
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
	// 実行権が無くても、open が interpreter や installer や別の URL へ渡す種類。
	launchers := []string{app, exe, command}
	for _, name := range []string{"a.scpt", "a.terminal", "a.tool", "a.pkg", "a.jar", "a.webloc", "a.inetloc", "a.fileloc", "A.COMMAND"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		launchers = append(launchers, p)
	}
	// 拡張子によらず、bundle (Contents/Info.plist を持つディレクトリ) は LaunchServices が中身を起動しうる。
	for _, name := range []string{"a.workflow", "a.prefPane", "plain-bundle"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(p, "Contents"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "Contents", "Info.plist"), []byte("<plist/>"), 0o600); err != nil {
			t.Fatal(err)
		}
		launchers = append(launchers, p)
	}
	// 文書の名前の symlink でも、指す先が起動するものなら開かない。
	link := filepath.Join(dir, "notes.txt")
	if err := os.Symlink(command, link); err != nil {
		t.Fatal(err)
	}
	launchers = append(launchers, link)
	for _, target := range launchers {
		d, opened := recordingDaemon(nil)
		if err := d.Open(target); err == nil || len(*opened) != 0 {
			t.Errorf("%s: err = %v, opened = %v", target, err, *opened)
		}
	}

	// 文書とディレクトリは開く。
	doc := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(doc, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "v1.2")
	if err := os.Mkdir(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{doc, folder} {
		d, opened := recordingDaemon(nil)
		if err := d.Open(target); err != nil || len(*opened) != 1 {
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

// placeEnv は置き場を決める環境変数の組。nil は未設定。
type placeEnv struct {
	home, xdgCache *string
}

func (e placeEnv) String() string {
	show := func(v *string) string {
		if v == nil {
			return "(未設定)"
		}
		return fmt.Sprintf("%q", *v)
	}
	return "HOME=" + show(e.home) + " XDG_CACHE_HOME=" + show(e.xdgCache)
}

func strp(s string) *string { return &s }

// placeEnvs は HOME の候補と XDG_CACHE_HOME の候補 (未設定、空、絶対、末尾の `/`、相対、空白) の全部の組を返す。
func placeEnvs(homes ...*string) []placeEnv {
	caches := []*string{nil, strp(""), strp("/xdg/cache"), strp("/xdg/cache/"), strp("rel/cache"), strp(" ")}
	var envs []placeEnv
	for _, h := range homes {
		for _, c := range caches {
			envs = append(envs, placeEnv{home: h, xdgCache: c})
		}
	}
	return envs
}

// hooksDir は hooks/ の絶対パス。
func hooksDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// placeEnviron は e を exec の環境にする。
func (e placeEnv) environ() []string {
	env := []string{"PATH=" + os.Getenv("PATH")}
	if e.home != nil {
		env = append(env, "HOME="+*e.home)
	}
	if e.xdgCache != nil {
		env = append(env, "XDG_CACHE_HOME="+*e.xdgCache)
	}
	return env
}

// place は 1 つの置き場の解決の結果。決められなければ err。
type place struct {
	path string
	err  error
}

// goPlaces は e の環境で、アプリ (gui/service.go と gui/upgrade.go) の daemonBin、stampPath、appPath を返す。
func goPlaces(t *testing.T, e placeEnv) [3]place {
	t.Helper()
	for k, v := range map[string]*string{"HOME": e.home, "XDG_CACHE_HOME": e.xdgCache} {
		t.Setenv(k, "")
		if v == nil {
			if err := os.Unsetenv(k); err != nil {
				t.Fatal(err)
			}
		} else {
			t.Setenv(k, *v)
		}
	}
	var out [3]place
	for i, f := range []func() (string, error){daemonBin, stampPath, appPath} {
		out[i].path, out[i].err = f()
	}
	return out
}

// agrees は Go の置き場と別の実装の置き場が同じ判定か (どちらも決められないか、どちらも同じパスに決める)。
// bash は決められない置き場を空にする (source 全体の失敗にはしない) ので、空も決められないとみなす。
func agrees(g place, path string, err error) bool {
	undecided := err != nil || path == ""
	if g.err != nil || undecided {
		return g.err != nil && undecided
	}
	return samePlace(g.path, path)
}

// bashPlaces は e の環境で hook と同じ `set -euo pipefail` の下に hooks/lib/daemon-bin.sh を source し、DAEMON_BIN、
// GUI_STAMP、GUI_APP を返す。source が失敗すれば error。Taskfile.yml の install (hooks/build-daemon.sh) も同じ定義を使う。
func bashPlaces(t *testing.T, e placeEnv) ([3]string, error) {
	t.Helper()
	script := `set -euo pipefail; SCRIPT_DIR="$1"; source "$1/lib/daemon-bin.sh"; printf '%s\n%s\n%s\n' "$DAEMON_BIN" "$GUI_STAMP" "$GUI_APP"`
	cmd := exec.Command("bash", "-c", script, "bash", hooksDir(t)) // #nosec G204 -- script は定数で、値は位置引数で渡る
	cmd.Env = e.environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return [3]string{}, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("bash の出力 %q", out)
	}
	return [3]string{lines[0], lines[1], lines[2]}, nil
}

// modBin は e の環境で mod の hooks/daemon-bin.ts の daemonBin を node で呼び、返したパスを返す。daemonBin が投げれば error。
// $.env.get は未設定の変数に undefined を返す。
func modBin(t *testing.T, e placeEnv) (string, error) {
	t.Helper()
	env := map[string]string{}
	if e.home != nil {
		env["HOME"] = *e.home
	}
	if e.xdgCache != nil {
		env["XDG_CACHE_HOME"] = *e.xdgCache
	}
	envJSON, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	script := `const m = await import(process.argv[1]); const env = JSON.parse(process.argv[2]);
process.stdout.write(await m.daemonBin({ env: { get: async (k) => env[k] } }))`
	cmd := exec.Command("node", "--input-type=module", "-e", script, filepath.Join(hooksDir(t), "daemon-bin.ts"), string(envJSON)) // #nosec G204 -- script は定数で、値は位置引数で渡る
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("node: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// samePlace は 2 つのパスが同じ置き場を指すか (`//` や末尾の `/` の違いは同じとみなす)。
func samePlace(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// checkDaemonBinPlaces は envs の各環境で、バイナリの置き場を 4 か所 (bash の daemon-bin.sh、それを使う Taskfile.yml の
// install、mod の daemon-bin.ts、アプリの daemonBin) が同じパスにするか、どれも決められないとして失敗するかを確かめる。
func checkDaemonBinPlaces(t *testing.T, envs []placeEnv) {
	t.Helper()
	for _, e := range envs {
		g := goPlaces(t, e)
		b, bErr := bashPlaces(t, e)
		m, mErr := modBin(t, e)
		if !agrees(g[0], b[0], bErr) || !agrees(g[0], m, mErr) {
			t.Errorf("%v: アプリ (%q, %v)、bash (%q, %v)、mod (%q, %v)", e, g[0].path, g[0].err, b[0], bErr, m, mErr)
		}
	}
}

// バイナリの置き場は、同じ環境変数の組に対して、bash の hook と Taskfile.yml の install (daemon-bin.sh)、mod
// (daemon-bin.ts)、アプリ (gui/service.go) が同じパスにする。
func TestDaemonBin_4か所の実装が同じ環境で同じ置き場を返す(t *testing.T) {
	// Taskfile.yml の install は hooks/build-daemon.sh を呼び、build-daemon.sh は daemon-bin.sh の DAEMON_BIN へ置く。
	taskfile, err := os.ReadFile(filepath.Join("..", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	install, _, _ := strings.Cut(strings.SplitN(string(taskfile), "\n  install:\n", 2)[1], "\n  gui:")
	build, err := os.ReadFile(filepath.Join(hooksDir(t), "build-daemon.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ in, text string }{
		{install, "- hooks/build-daemon.sh"},
		{string(build), `source "$SCRIPT_DIR/lib/daemon-bin.sh"`},
		{string(build), `mv "$tmp_bin" "$DAEMON_BIN"`},
	} {
		if !strings.Contains(want.in, want.text) {
			t.Fatalf("install の経路に %q が無い", want.text)
		}
	}
	checkDaemonBinPlaces(t, placeEnvs(strp("/home/u"), strp("/home/a b")))
}

// HOME が空か未設定の環境でも、4 か所の実装はバイナリの置き場を同じパスにするか、どれも決められないとして失敗する。
// 相対パスは返さない。
func TestDaemonBin_HOMEが無くても4か所の実装が同じ置き場を返す(t *testing.T) {
	envs := placeEnvs(nil, strp(""))
	checkDaemonBinPlaces(t, envs)
	for _, e := range envs {
		if g := goPlaces(t, e)[0]; g.err == nil && !filepath.IsAbs(g.path) {
			t.Errorf("%v: アプリが相対パス %q を返す", e, g.path)
		}
	}
}

// アプリの stamp (agent-tasks.version) と .app の置き場は、同じ環境変数の組に対して、daemon-bin.sh の GUI_STAMP と GUI_APP と
// 同じパスになる。
func TestGUIPlaces_stampとアプリの置き場はbashと同じ(t *testing.T) {
	checkGUIPlaces(t, placeEnvs(strp("/home/u"), strp("/home/a b")))
}

// HOME が空か未設定の環境でも、アプリの stamp と .app の置き場は daemon-bin.sh の GUI_STAMP と GUI_APP と同じパスになるか、
// どちらも決められないとして失敗する。
func TestGUIPlaces_HOMEが無くてもstampとアプリの置き場はbashと同じ(t *testing.T) {
	envs := placeEnvs(strp(""), nil)
	checkGUIPlaces(t, envs)
	for _, e := range envs {
		places := goPlaces(t, e)
		for _, g := range places[1:] {
			if g.err == nil && !filepath.IsAbs(g.path) {
				t.Errorf("%v: アプリが相対パス %q を返す", e, g.path)
			}
		}
	}
}

// checkGUIPlaces は envs の各環境で、アプリの stampPath と appPath が daemon-bin.sh の GUI_STAMP と GUI_APP と同じかを確かめる。
func checkGUIPlaces(t *testing.T, envs []placeEnv) {
	t.Helper()
	for _, e := range envs {
		g := goPlaces(t, e)
		b, err := bashPlaces(t, e)
		if !agrees(g[1], b[1], err) || !agrees(g[2], b[2], err) {
			t.Errorf("%v: stamp アプリ (%q, %v) bash %q、app アプリ (%q, %v) bash %q (bash %v)", e, g[1].path, g[1].err, b[1], g[2].path, g[2].err, b[2], err)
		}
	}
}

var (
	// frontendCall はフロントエンドがバイナリのサブコマンドを走らせる呼び出し (io.run、io.park、daemon.run、daemon.park)。
	frontendCall = regexp.MustCompile(`\b(?:io|daemon)\.(?:run|park)\(`)
	// frontendLiteralCall は frontendCall のうち、command を文字列の定数で渡すもの。
	frontendLiteralCall = regexp.MustCompile(`\b(?:io|daemon)\.(?:run|park)\(\s*"([^"]*)"`)
)

// フロントエンドが Daemon.Run へ渡す command は、どの呼び出しでも文字列の定数で、Go の commands の鍵に含まれる
// (含まれないと、その操作は画面から押しても「呼べないコマンド」で必ず失敗する)。
func TestRun_フロントエンドが渡すcommandはcommandsの鍵に含まれる(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("frontend", "src", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, f := range files {
		src, err := os.ReadFile(f) // #nosec G304 -- frontend/src の固定の glob
		if err != nil {
			t.Fatal(err)
		}
		all := frontendCall.FindAllIndex(src, -1)
		literal := frontendLiteralCall.FindAllSubmatch(src, -1)
		if len(all) != len(literal) {
			t.Errorf("%s: command を定数で渡さない呼び出しがあり、commands の鍵と突き合わせられない (%d 件中 %d 件が定数)", f, len(all), len(literal))
		}
		for _, m := range literal {
			calls++
			if _, ok := commands[string(m[1])]; !ok {
				t.Errorf("%s: %q は commands に無い", f, m[1])
			}
		}
	}
	if calls == 0 {
		t.Fatal("フロントエンドの呼び出しを 1 つも拾えない")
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
