package launch

import (
	"errors"
	"os"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
)

func TestEnsure_LockHeldDoesNotSpawn(t *testing.T) {
	p := apppath.New(t.TempDir(), "", "")
	held, err := daemonstate.AcquireLock(daemonstate.LockFile(p))
	if err != nil {
		t.Fatalf("セットアップの AcquireLock() error = %v", err)
	}
	t.Cleanup(func() { _ = held.Close() })

	spawned := 0
	action, err := ensure(p, func(*os.File) error {
		spawned++
		return nil
	})
	if err != nil {
		t.Fatalf("ensure() error = %v, want nil (動いている daemon があれば何もしない)", err)
	}
	if action != AlreadyRunning {
		t.Errorf("action = %q, want %q", action, AlreadyRunning)
	}
	if spawned != 0 {
		t.Errorf("spawn が %d 回呼ばれた, want 0", spawned)
	}
}

// lock が空いていれば、lock を持ったまま spawn に渡し (子へ継がせる)、起こした後で自分の分を離す。spawn の間に別の
// 起動や stop が「daemon が居ない」と読む窓を作らない。
func TestEnsure_LockFreeSpawnsWithLockAndReleases(t *testing.T) {
	p := apppath.New(t.TempDir(), "", "")
	spawned := 0
	action, err := ensure(p, func(lock *os.File) error {
		spawned++
		if lock == nil {
			t.Error("spawn に lock が渡らない")
		}
		if f, err := daemonstate.AcquireLock(daemonstate.LockFile(p)); !errors.Is(err, daemonstate.ErrAlreadyRunning) {
			if f != nil {
				_ = f.Close()
			}
			t.Errorf("spawn の間に別の process が lock を取れる (err = %v)", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ensure() error = %v", err)
	}
	if action != Started {
		t.Errorf("action = %q, want %q", action, Started)
	}
	if spawned != 1 {
		t.Errorf("spawn が %d 回呼ばれた, want 1", spawned)
	}
	// 子へ継がせていない (fake の spawn) ので、親が離した後は誰も持っていない。
	f, err := daemonstate.AcquireLock(daemonstate.LockFile(p))
	if err != nil {
		t.Fatalf("ensure の後に lock が残っている: %v", err)
	}
	_ = f.Close()
}
