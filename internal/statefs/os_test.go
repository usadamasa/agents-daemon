package statefs_test

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

const holderEnv = "STATEFS_TEST_LOCK_HOLDER"

// TestLockHolder は TestOS_別プロセスが持つlockは取れない の子として、lock を取って知らせ、stdin が閉じるまで持つ。
func TestLockHolder(t *testing.T) {
	path := os.Getenv(holderEnv)
	if path == "" {
		t.Skip("TestOS_別プロセスが持つlockは取れない の子としてだけ動く")
	}
	held, err := statefs.OS().TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatal(err)
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	_ = held.Unlock()
}

// lock はプロセスをまたいで排他になる (hook、CLI、daemon が同じ state を触る)。Mem の実装はプロセスの中の排他だけを持つので、
// この性質は OS の実装でだけ確かめる。
func TestOS_別プロセスが持つlockは取れない(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.lock")
	// #nosec G204 -- 自分自身のテストバイナリを起こし直す
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHolder$", "-test.count=1")
	cmd.Env = append(os.Environ(), holderEnv+"="+path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "held\n" {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("子が lock を取れなかった: %q %v", line, err)
	}
	fsys := statefs.OS()
	if _, err := fsys.TryLock(path); !errors.Is(err, statefs.ErrLocked) {
		t.Errorf("別プロセスが持つ lock の TryLock = %v, want ErrLocked", err)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("子が失敗した: %v", err)
	}
	held, err := fsys.TryLock(path)
	if err != nil {
		t.Fatalf("子が終わった後の TryLock = %v", err)
	}
	_ = held.Unlock()
}
