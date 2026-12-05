package daemonstate

// lock の引き継ぎと Stop を、実際に起こした process (このテストのバイナリを helper として起こし直したもの) で確かめる。
// flock が fd を継いだ子の間は外れないこと、孫へは継がれないことは OS の振る舞いで、fake では確かめられない。

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

const (
	helperModeEnv = "DAEMONSTATE_HELPER_MODE"
	helperRootEnv = "DAEMONSTATE_HELPER_ROOT"
)

// TestHelperProcess は helper として起こされたときだけ動く。mode ごとに次をして、準備ができたら stdout へ 1 行書く。
//   - hold: 継いだ lock (無ければ取る) を持ち、SIGTERM まで待つ
//   - grandchild: 継いだ lock を持ち、sleep を孫として起こして、その pid を書いて終わる
//   - daemon: lock を持ち、PID ファイルを書き、SIGTERM で PID ファイルを消して終わる
//   - replace: daemon と同じだが、SIGTERM で PID ファイルを消した後、lock を継がせた daemon を起こしてから終わる
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperModeEnv)
	if mode == "" {
		t.Skip("helper として起こされたときだけ動く")
	}
	os.Exit(runHelper(mode, os.Getenv(helperRootEnv)))
}

func runHelper(mode, root string) int {
	p := helperPaths(root)
	lock, err := AcquireOrInheritLock(LockFile(p))
	if err != nil {
		fmt.Fprintln(os.Stderr, "lock:", err)
		return 2
	}
	defer func() { _ = lock.Close() }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	switch mode {
	case "hold":
		fmt.Println("ready")
		<-sig
	case "grandchild":
		cmd := exec.Command("sleep", "30")
		if err := cmd.Start(); err != nil {
			return 3
		}
		fmt.Println(cmd.Process.Pid)
	case "daemon", "replace":
		if err := WritePIDFile(statefs.OS(), p.PIDFile(), os.Getpid()); err != nil {
			return 4
		}
		fmt.Println("ready")
		<-sig
		_ = RemoveOwnPIDFile(statefs.OS(), p.PIDFile(), os.Getpid())
		if mode == "replace" {
			next := helperCommand(root, "daemon")
			HandOver(next, lock)
			if err := next.Start(); err != nil {
				return 5
			}
			_ = next.Process.Release()
		}
	}
	return 0
}

func helperPaths(root string) apppath.Paths {
	return apppath.New(root, filepath.Join(root, "state"), "")
}

func helperCommand(root, mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$") // #nosec G204 -- このテストのバイナリ
	cmd.Env = append(os.Environ(), helperModeEnv+"="+mode, helperRootEnv+"="+root)
	return cmd
}

// startHelper は helper を起こし、準備の 1 行を読んで返す。test の終わりに残っていれば止める。
func startHelper(t *testing.T, cmd *exec.Cmd) (string, <-chan error) {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("helper の起動に失敗: %v", err)
	}
	exited := make(chan error, 1)
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(out).ReadString('\n')
		line <- strings.TrimSpace(s)
		exited <- cmd.Wait()
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	select {
	case s := <-line:
		return s, exited
	case <-time.After(10 * time.Second):
		t.Fatal("helper が準備の 1 行を書かない")
		return "", nil
	}
}

func lockFree(p apppath.Paths) bool {
	f, err := AcquireLock(LockFile(p))
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// 親が lock を継がせて離しても、子が持つ間は誰も lock を取れない。子が終わると取れる。
func TestHandOver_子が継いだlockは親が離しても子が終わるまで外れない(t *testing.T) {
	root := t.TempDir()
	p := helperPaths(root)
	lock, err := AcquireLock(LockFile(p))
	if err != nil {
		t.Fatal(err)
	}
	cmd := helperCommand(root, "hold")
	HandOver(cmd, lock)
	if s, _ := startHelper(t, cmd); s != "ready" {
		t.Fatalf("helper の準備の行 = %q", s)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(LockFile(p)); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("親が離した後に lock を取れた (子が継いでいない): %v", err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return lockFree(p) }, "子が終わった後に lock が外れない")
}

// 継いだ lock は、子が起こす孫へは継がれない。子が終われば、孫が残っていても lock は外れる。
func TestHandOver_孫へはlockを継がせない(t *testing.T) {
	root := t.TempDir()
	p := helperPaths(root)
	lock, err := AcquireLock(LockFile(p))
	if err != nil {
		t.Fatal(err)
	}
	cmd := helperCommand(root, "grandchild")
	HandOver(cmd, lock)
	s, exited := startHelper(t, cmd)
	_ = lock.Close()
	grandchild, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("孫の pid を読めない: %q", s)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandchild, syscall.SIGKILL) })
	<-exited
	if !PIDAlive(grandchild) {
		t.Fatal("孫が先に終わった (確かめる前提が崩れた)")
	}
	waitFor(t, func() bool { return lockFree(p) }, "子が終わった後も、孫が lock を持っている")
}

// Stop は lock を持つ daemon へ SIGTERM を送り、終わるのを待つ。
func TestStop_lockを持つdaemonを止める(t *testing.T) {
	root := t.TempDir()
	p := helperPaths(root)
	cmd := helperCommand(root, "daemon")
	if s, _ := startHelper(t, cmd); s != "ready" {
		t.Fatalf("helper の準備の行 = %q", s)
	}
	res, err := Stop(p, 5*time.Second)
	if err != nil || !res.WasRunning || res.PID != cmd.Process.Pid {
		t.Fatalf("Stop = %+v, %v; want pid %d を止めた", res, err, cmd.Process.Pid)
	}
	if !lockFree(p) {
		t.Fatal("Stop が返った後も lock が持たれている")
	}
}

// 送った daemon が lock を継がせた後継を起こして終わっても、Stop は後継にも送り、daemon が居なくなってから返る。
func TestStop_lockを継いだ後継も止める(t *testing.T) {
	root := t.TempDir()
	p := helperPaths(root)
	cmd := helperCommand(root, "replace")
	if s, _ := startHelper(t, cmd); s != "ready" {
		t.Fatalf("helper の準備の行 = %q", s)
	}
	res, err := Stop(p, 8*time.Second)
	if err != nil || !res.WasRunning {
		t.Fatalf("Stop = %+v, %v", res, err)
	}
	if res.PID == cmd.Process.Pid {
		t.Fatalf("Stop が最後に止めたのが入れ替わる前の daemon (pid %d)。後継に送っていない", res.PID)
	}
	if !lockFree(p) {
		t.Fatal("Stop が返った後も後継が lock を持っている")
	}
}

// lock が持たれていても、PID ファイルの pid がその PID ファイルより後に起きた process (使い回された pid) なら送らない。
func TestStop_PIDファイルより後に起きたprocessへ送らない(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("起動時刻で pid の使い回しを見分けるのは macOS だけ")
	}
	root := t.TempDir()
	p := helperPaths(root)
	lock, err := AcquireLock(LockFile(p))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	// 前の daemon が書いた PID ファイルの pid を、後から起きた sleep が使っている形。
	if err := WritePIDFile(statefs.OS(), p.PIDFile(), cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	written := time.Now().Add(-time.Minute)
	if err := os.Chtimes(p.PIDFile(), written, written); err != nil {
		t.Fatal(err)
	}

	if res, err := Stop(p, 500*time.Millisecond); err == nil || res.WasRunning {
		t.Fatalf("Stop = %+v, %v; want 確かめられずに error", res, err)
	}
	select {
	case werr := <-exited:
		t.Fatalf("Stop が PID ファイルより後に起きた process (pid %d) を止めた: %v", cmd.Process.Pid, werr)
	case <-time.After(300 * time.Millisecond):
	}
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
