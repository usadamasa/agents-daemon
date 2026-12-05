// Package unloggedtest は、一時ディレクトリへ大量のファイル操作をするテストを、go が test の入力として
// 記録しない子のテストプロセスで動かす。
//
// go test は、テストが開いたファイルと stat したパスを 1 操作 1 行で記録し、cache を使う前に全行を確かめ直す。
// 行の数だけ時間がかかるので、乱択の seed を回して一時ディレクトリを読み書きするテストは、cache が当たっても
// 数秒を要する。子のプロセスの記録は、一時ディレクトリの下を除いて親で操作し直し、親の記録へ載せる。
// 一時ディレクトリの下はテスト自身が作ったファイルで、テストの外から変わる入力ではない。
package unloggedtest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// childEnv は子のプロセスへ、本体を動かすテストの名前を渡す。
const childEnv = "AGENTS_DAEMON_UNLOGGED_TEST"

// Run は body を、go test が test の入力を記録しない子のテストプロセスで動かす。呼べるのは最上位のテストだけ。
// go test が入力を記録しない実行 (cache の対象でない) と、coverage を取る実行では、body をそのまま動かす。
// 子は coverage の計数を親へ返さない。子で body が t.Skip すると、走らなかったとみなして親を落とす。
func Run(t *testing.T, body func(t *testing.T)) {
	t.Helper()
	if os.Getenv(childEnv) == t.Name() {
		body(t)
		return
	}
	if flagValue("test.testlogfile") == "" || flagValue("test.coverprofile") != "" || flagValue("test.gocoverdir") != "" {
		body(t)
		return
	}
	if strings.Contains(t.Name(), "/") {
		t.Fatalf("unloggedtest.Run はサブテスト %s から呼べない", t.Name())
	}
	logPath := filepath.Join(t.TempDir(), "testlog")
	out, err := runChild(t, logPath)
	if err != nil {
		t.Fatalf("子のテストプロセスが失敗した: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("--- PASS: "+t.Name()+" ")) {
		t.Fatalf("子のテストプロセスで %s が走っていない\n%s", t.Name(), out)
	}
	if err := replay(logPath); err != nil {
		t.Fatalf("子のテストの入力を記録し直せない: %v", err)
	}
}

func runChild(t *testing.T, logPath string) ([]byte, error) {
	t.Helper()
	ctx := context.Background()
	args := []string{
		"-test.run=^" + regexp.QuoteMeta(t.Name()) + "$",
		"-test.count=1",
		"-test.v=true",
		"-test.testlogfile=" + logPath,
	}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
		args = append(args, "-test.timeout="+time.Until(deadline).String())
	}
	// 自分自身のテストバイナリを、自分のテストの名前で起こし直す。
	cmd := exec.CommandContext(ctx, os.Args[0], args...) // #nosec G204 G702 -- 引数は自分のテストバイナリと自分のテストの名前
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	return cmd.CombinedOutput()
}

// replay は子の記録のうち一時ディレクトリの外を指す行を、同じ操作で親の記録へ載せる。
func replay(logPath string) error {
	f, err := os.Open(logPath) // #nosec G304 -- Run が一時ディレクトリに作ったパス
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	ops, err := parse(f, tempRoots())
	if err != nil {
		return err
	}
	for _, o := range ops {
		switch o.op {
		case "getenv":
			_ = os.Getenv(o.name)
		case "stat":
			_, _ = os.Stat(o.name)
		case "open":
			if f, err := os.Open(o.name); err == nil { // #nosec G304 -- 子のテストが開いたパスを開き直す
				_ = f.Close()
			}
		}
	}
	return nil
}

// testlogHeader は go の testlog (internal/testlog) の先頭行。go test は先頭がこの行でない記録を読まない。
const testlogHeader = "# test log"

type entry struct{ op, name string }

// parse は子の記録から、親で操作し直す行を重複を除いて返す。形式が go の testlog と食い違えば error を返す。
// 読めない行を飛ばすと、子が読んだ入力が親の記録から黙って欠け、入力が変わっても古い結果の cache が当たる。
func parse(r io.Reader, temps []string) ([]entry, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	if !sc.Scan() || sc.Text() != testlogHeader {
		if err := sc.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("記録の先頭が %q でない", testlogHeader)
	}
	var ops []entry
	seen := map[string]bool{}
	for sc.Scan() {
		line := sc.Text()
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		op, name, ok := strings.Cut(line, " ")
		if !ok || name == "" {
			return nil, fmt.Errorf("記録の行を読めない: %q", line)
		}
		switch op {
		case "getenv":
			if name != childEnv {
				ops = append(ops, entry{op, name})
			}
		case "stat", "open":
			// 相対パスは子と親で同じ作業ディレクトリから引く。
			if !under(name, temps) {
				ops = append(ops, entry{op, name})
			}
		case "chdir":
			return nil, errors.New("子のテストが chdir した記録は載せ直せない")
		default:
			return nil, fmt.Errorf("記録の操作 %q を知らない: %q", op, line)
		}
	}
	return ops, sc.Err()
}

func tempRoots() []string {
	root := filepath.Clean(os.TempDir())
	roots := []string{root}
	if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
		roots = append(roots, resolved)
	}
	return roots
}

func under(name string, roots []string) bool {
	for _, root := range roots {
		if name == root || strings.HasPrefix(name, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func flagValue(name string) string {
	f := flag.Lookup(name)
	if f == nil {
		return ""
	}
	return f.Value.String()
}
