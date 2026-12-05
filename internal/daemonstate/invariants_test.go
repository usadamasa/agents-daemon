package daemonstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

const lockSeeds = 50

// 同じ lock file を並行に取りにいく任意の数の取得のうち、取れるのはちょうど 1 つで、残りはどれも ErrAlreadyRunning になる。
// 持ち主が離した後は、次の並行の取得でもちょうど 1 つが取れる (#227)。
// 同じ path を別々に open した fd は独立した open file description なので、同じ process の中でも flock は競合する。
func TestAcquireLock_並行の取得で持ち主は高々1つで離せば取り直せる(t *testing.T) {
	for seed := range lockSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		path := filepath.Join(t.TempDir(), "state", "daemon.lock")
		for round := range 1 + r.IntN(4) {
			n := 2 + r.IntN(15)
			files := make([]*os.File, n)
			errs := make([]error, n)
			start := make(chan struct{})
			var attempted, wg sync.WaitGroup
			attempted.Add(n)
			wg.Add(n)
			for i := range n {
				go func() {
					defer wg.Done()
					<-start
					files[i], errs[i] = AcquireLock(path)
					attempted.Done()
					// 取れた側は全員が試し終えるまで持ち続ける。
					attempted.Wait()
				}()
			}
			close(start)
			wg.Wait()

			var winners []int
			for i := range n {
				switch {
				case errs[i] == nil:
					winners = append(winners, i)
				case !errors.Is(errs[i], ErrAlreadyRunning):
					t.Fatalf("seed %d round %d: 取得 %d のエラーが ErrAlreadyRunning でない: %v", seed, round, i, errs[i])
				}
			}
			for _, i := range winners {
				if err := files[i].Close(); err != nil {
					t.Fatal(err)
				}
			}
			if len(winners) != 1 {
				t.Fatalf("seed %d round %d: %d 個の並行の取得のうち %d 個が lock を取った (want 1)", seed, round, n, len(winners))
			}
		}
	}
}

const exitedSeeds = 300

// SessionExited が nil を返すのは、PID ファイルの daemon が生きていて、その daemon 自身が after より後に書いた
// status.json に、セッションの pane が 1 つも無いときだけ。それ以外の組み合わせはどれも理由を返す。
func TestSessionExited_nilは今のdaemonが後に書いたstatusにpaneが無いときだけ(t *testing.T) {
	me := os.Getpid()
	dead := deadPID(t)
	after := time.Date(2026, 10, 18, 9, 0, 0, 0, time.UTC)
	const target = "s-target"
	for seed := range exitedSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), 40)) // #nosec G115 -- seed は非負
		fsys := statefsmem.New()
		p := apppath.New("/home", "/state", "")

		// PID ファイル: 無い、壊れている、終了した process、このテストの process (動いている daemon の役)。
		// 境目の組み合わせを十分に引けるよう、動いている daemon と今の daemon の status.json は半分の確率で選ぶ。
		pidKind := []int{0, 1, 2, 3, 3, 3}[r.IntN(6)]
		switch pidKind {
		case 1:
			writeTestFile(t, fsys, p.PIDFile(), "not-a-pid\n")
		case 2:
			writeTestFile(t, fsys, p.PIDFile(), strconv.Itoa(dead)+"\n")
		case 3:
			writeTestFile(t, fsys, p.PIDFile(), strconv.Itoa(me)+"\n")
		}
		daemonAlive := pidKind == 3

		// status.json: 無い、今の daemon が書いた、別の pid が書いた。
		snapKind := []int{0, 1, 1, 2}[r.IntN(4)]
		at := after.Add(time.Duration(r.IntN(3)-1) * time.Second)
		var panes []PaneStatus
		var sids []string
		hasTarget := false
		for i := range r.IntN(4) {
			sid := []string{target, "s-other", ""}[r.IntN(3)]
			hasTarget = hasTarget || sid == target
			sids = append(sids, sid)
			panes = append(panes, PaneStatus{PaneID: fmt.Sprint("b", i), SessionID: sid})
		}
		switch snapKind {
		case 1:
			writeSnapshotWith(t, fsys, p, me, at, panes)
		case 2:
			writeSnapshotWith(t, fsys, p, me+100000, at, panes)
		}

		err := SessionExited(fsys, p, target, after)
		want := daemonAlive && snapKind == 1 && at.After(after) && !hasTarget
		if (err == nil) != want {
			t.Fatalf("seed %d: pid=%d snap=%d at=%s pane の session=%q: SessionExited error = %v, want nil=%v",
				seed, pidKind, snapKind, at.Sub(after), sids, err, want)
		}
	}
}

func writeSnapshotWith(t *testing.T, fsys statefs.FS, p apppath.Paths, pid int, at time.Time, panes []PaneStatus) {
	t.Helper()
	data, err := json.Marshal(StatusSnapshot{PID: pid, UpdatedAt: at, Panes: panes})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, fsys, p.StatusFile(), string(data))
}

// Stop が SIGTERM を送るのは daemon (lock を持つ process) だけ。PID ファイルに残った pid が daemon でない別の process に
// 使い回されていても、その process を止めない。
func TestStop_daemonでないprocessへsignalを送らない(t *testing.T) {
	root := t.TempDir()
	p := apppath.New(root, filepath.Join(root, "state"), "")
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("子 process の起動に失敗: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})
	// lock は誰も持っていない (daemon は居ない)。PID ファイルだけが別の process の pid を指す。
	if err := WritePIDFile(statefs.OS(), p.PIDFile(), cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}

	res, err := Stop(p, 2*time.Second)

	select {
	case werr := <-exited:
		exited <- werr
		t.Fatalf("Stop が daemon でない process (pid %d) を止めた: result=%+v err=%v wait=%v", cmd.Process.Pid, res, err, werr)
	case <-time.After(300 * time.Millisecond):
	}
}
