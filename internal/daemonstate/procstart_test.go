package daemonstate

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// 起こした process の起動時刻は、起こす前と起こした後の間にある。終わった process は読めない。
func TestProcessStartTime_起こしたprocessの起動時刻を返す(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("起動時刻を読むのは macOS だけ")
	}
	before := time.Now()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("子 process の起動に失敗: %v", err)
	}
	after := time.Now()
	pid := cmd.Process.Pid

	got, ok := ProcessStartTime(pid)
	if !ok || got.Before(before) || got.After(after) {
		t.Fatalf("ProcessStartTime(%d) = %v, %v; want %v から %v の間", pid, got, ok, before, after)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if got, ok := ProcessStartTime(pid); ok {
		t.Fatalf("終わった process (pid %d) の起動時刻 %v を返した", pid, got)
	}
	if _, ok := ProcessStartTime(0); ok {
		t.Fatal("pid 0 の起動時刻を返した")
	}
}
