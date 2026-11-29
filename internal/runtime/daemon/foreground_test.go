package daemon

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
)

// lockedPaths は lock を取った状態の Paths を返す。lock は test の終わりに離す。
func lockedPaths(t *testing.T) apppath.Paths {
	t.Helper()
	p := apppath.New(t.TempDir(), "", "")
	f, err := daemonstate.AcquireLock(daemonstate.LockFile(p))
	if err != nil {
		t.Fatalf("セットアップの AcquireLock() error = %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return p
}

func TestRunForeground_LockHeldReturnsErrAlreadyRunning(t *testing.T) {
	p := lockedPaths(t)
	// lock の判定は設定の読み込みや rex への到達確認より前。rex の block の外でもここで戻る。
	err := RunForeground(context.Background(), p, false)
	if !errors.Is(err, daemonstate.ErrAlreadyRunning) {
		t.Fatalf("RunForeground() error = %v, want ErrAlreadyRunning", err)
	}
	if _, statErr := os.Stat(p.PIDFile()); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("lock を取れなかった側が pid file を書いた: err = %v", statErr)
	}
}
