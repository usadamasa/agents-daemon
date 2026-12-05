package daemonstate

import (
	"strconv"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// ReadPIDFile はどんな中身の PID ファイルでも error を返さない (読めない中身は pid 0 で、reclaim できる状態)。
// pid 0 でない値を返すのは、前後の空白を除いた中身が整数として読めたときだけ。
func FuzzReadPIDFile(f *testing.F) {
	for _, s := range []string{"", "12345\n", " 42 ", "abc", "-1\n", "0", "+7", "99999999999999999999999", "1 2", "\x00", "１２３"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		fsys := statefsmem.New()
		path := "/daemon.pid"
		if err := statefsmem.WriteFile(fsys, path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		pid, err := ReadPIDFile(fsys, path)
		if err != nil {
			t.Fatalf("ReadPIDFile(%q) error = %v", data, err)
		}
		if pid == 0 {
			return
		}
		if _, perr := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); perr != nil {
			t.Fatalf("ReadPIDFile(%q) = %d: 整数として読めない中身から pid を返した", data, pid)
		}
	})
}

// WritePIDFile で書いた任意の pid は ReadPIDFile で同じ値に戻る。
func FuzzWritePIDFile(f *testing.F) {
	for _, pid := range []int{1, 12345, 1 << 30, -1, 0} {
		f.Add(pid)
	}
	f.Fuzz(func(t *testing.T, pid int) {
		fsys := statefsmem.New()
		path := "/state/daemon.pid"
		if err := WritePIDFile(fsys, path, pid); err != nil {
			t.Fatal(err)
		}
		got, err := ReadPIDFile(fsys, path)
		if err != nil || got != pid {
			t.Fatalf("WritePIDFile(%d) の後の ReadPIDFile = (%d, %v)", pid, got, err)
		}
	})
}
