package daemonstate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// StopTimeout は SIGTERM 送信後、daemon の終了を待つ最大時間。
const StopTimeout = 10 * time.Second

// StopResult は Stop が止めた daemon。起動していなければ WasRunning は false。`stop --json` はこれをそのまま出す。
type StopResult struct {
	WasRunning bool `json:"was_running"`
	PID        int  `json:"pid,omitempty"`
}

// stopPoll は Stop が lock と PID ファイルを見直す間隔。
const stopPoll = 200 * time.Millisecond

// Stop は動いている daemon (lock を持つ process) へ SIGTERM を送り、lock が外れる (daemon が 1 つも居なくなる) のを
// 確かめてから戻る。
//
//   - lock を取れたら daemon は居ない。lock を持ったまま、残った PID ファイル (死んだ daemon の残り) を消す。lock の中なので、
//     起動した daemon が書いた PID ファイルを消さない
//   - lock を取れなければ、PID ファイルの pid がその PID ファイルを書いた process (起動時刻が PID ファイルより前) のときだけ
//     送る。PID ファイルの無い起動の途中と、pid が別の process に使い回された残りには送らず、読み直す
//   - 送った daemon が終わっても lock が外れなければ、lock を継いだ後継 (入れ替わり、`--ensure`) にも送る
//
// 生存と起動時刻を確かめてから送るまでの間に daemon が終わって pid が使い回される窓は、pid で signal を送る限り残る
// (macOS に pidfd が無い。models/daemonlife の ReuseInGap)。
func Stop(p apppath.Paths, timeout time.Duration) (StopResult, error) {
	deadline := time.Now().Add(timeout)
	var res StopResult
	// signaled は送った process (pid と起動時刻の組)。同じ process へは 1 度だけ送る。
	type target struct {
		pid     int
		started time.Time
	}
	signaled := map[target]bool{}
	for {
		lock, err := AcquireLock(LockFile(p))
		if err == nil {
			err = removePIDFile(statefs.OS(), p.PIDFile())
			_ = lock.Close()
			return res, err
		}
		if !errors.Is(err, ErrAlreadyRunning) {
			return StopResult{}, err
		}
		if pid, started, ok := daemonPID(p); ok && !signaled[target{pid, started.UTC()}] {
			if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
				return StopResult{}, fmt.Errorf("daemon (pid %d) への SIGTERM 送信に失敗: %w\n"+
					"Claude Code のセッション内 (sandbox) から実行するとシグナル送信がブロックされることがあります。"+
					"通常のターミナルから実行するか、daemon のアイドル自動終了を待ってください。", pid, err)
			}
			signaled[target{pid, started.UTC()}] = true
			res = StopResult{WasRunning: true, PID: pid}
		}
		if !time.Now().Before(deadline) {
			if res.WasRunning {
				return StopResult{}, fmt.Errorf("daemon (pid %d) が %s 以内に終了しませんでした", res.PID, timeout)
			}
			return StopResult{}, fmt.Errorf("daemon の lock は持たれているが、PID ファイル (%s) から %s 以内に daemon を確かめられませんでした", p.PIDFile(), timeout)
		}
		time.Sleep(stopPoll)
	}
}

// daemonPID は PID ファイルの pid と、その process の起動時刻を返す。PID ファイルが無い、process が居ない、起動時刻が
// PID ファイルより後 (PID ファイルを書いた daemon が終わり、pid が別の process に使い回された) なら ok が false。
// 起動時刻を読めない OS (macOS 以外) では生存だけで決め、started はゼロ値。
func daemonPID(p apppath.Paths) (pid int, started time.Time, ok bool) {
	info, err := os.Stat(p.PIDFile())
	if err != nil {
		return 0, time.Time{}, false
	}
	pid, err = ReadPIDFile(statefs.OS(), p.PIDFile())
	if err != nil || pid == 0 || !PIDAlive(pid) {
		return 0, time.Time{}, false
	}
	started, known := ProcessStartTime(pid)
	if known && started.After(info.ModTime()) {
		return 0, time.Time{}, false
	}
	return pid, started, true
}

// WriteStop は Stop の結果を人が読む 1 行で w に書く。
func WriteStop(w io.Writer, res StopResult) {
	if !res.WasRunning {
		_, _ = fmt.Fprintln(w, "daemon は起動していません")
		return
	}
	_, _ = fmt.Fprintf(w, "daemon (pid %d) を停止しました\n", res.PID)
}
