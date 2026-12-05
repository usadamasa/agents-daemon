package daemonstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func writeTestFile(t *testing.T, fsys statefs.FS, path, data string) {
	t.Helper()
	if err := fsys.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := statefsmem.WriteFile(fsys, path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeSnapshot は pid の daemon が at に書いた status.json を置く。
func writeSnapshot(t *testing.T, fsys statefs.FS, p apppath.Paths, pid int, at time.Time) {
	t.Helper()
	data, err := json.Marshal(StatusSnapshot{PID: pid, UpdatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, fsys, p.StatusFile(), string(data))
}

// Running は動いている daemon (このテストプロセス) の pid を返し、前の daemon が残した status.json は今の daemon の
// ものとして返さない。
func TestRunning(t *testing.T) {
	me := os.Getpid()
	fsys := statefsmem.New()
	p := apppath.New("/home", "/state", "")
	if pid, snap, err := Running(fsys, p); err != nil || pid != 0 || snap != nil {
		t.Errorf("pid ファイルが無い: Running() = %d, %v, %v", pid, snap, err)
	}
	writeTestFile(t, fsys, p.PIDFile(), strconv.Itoa(me)+"\n")
	if pid, snap, err := Running(fsys, p); err != nil || pid != me || snap != nil {
		t.Errorf("status.json が無い: Running() = %d, %v, %v", pid, snap, err)
	}
	writeSnapshot(t, fsys, p, me+100000, time.Now())
	if pid, snap, err := Running(fsys, p); err != nil || pid != me || snap != nil {
		t.Errorf("前の daemon の status.json: Running() = %d, %v, %v", pid, snap, err)
	}
	writeSnapshot(t, fsys, p, me, time.Now())
	if pid, snap, err := Running(fsys, p); err != nil || pid != me || snap == nil || snap.PID != me {
		t.Errorf("今の daemon の status.json: Running() = %d, %v, %v", pid, snap, err)
	}
}
