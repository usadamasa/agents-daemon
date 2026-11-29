package daemonstate

import (
	"encoding/binary"
	"syscall"
	"time"
	"unsafe"
)

// kinfoProcSize は macOS の struct kinfo_proc の大きさ (arm64 と amd64 で同じ)。
const kinfoProcSize = 648

// ProcessStartTime は pid の process が起動した時刻を返す。process が居ないか読めなければ ok が false。
// sysctl の kern.proc.pid.<pid> が返す kinfo_proc の先頭 (kp_proc.p_un.__p_starttime の timeval) を読む。
// signal 0 と違い、pid が別の process に使い回されたかを起動時刻で見分けられる。
func ProcessStartTime(pid int) (time.Time, bool) {
	if pid <= 0 || pid > 1<<31-1 {
		return time.Time{}, false
	}
	mib := [4]int32{1 /* CTL_KERN */, 14 /* KERN_PROC */, 1 /* KERN_PROC_PID */, int32(pid)}
	buf := make([]byte, kinfoProcSize)
	n := uintptr(len(buf))
	// #nosec G103 -- sysctl(2) に MIB と出力の領域を渡す。標準ライブラリに kinfo_proc を読む口が無い
	_, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0, 0)
	if errno != 0 || n < 16 {
		return time.Time{}, false
	}
	sec := int64(binary.LittleEndian.Uint64(buf[0:8]))          // #nosec G115 -- timeval の tv_sec
	usec := int64(int32(binary.LittleEndian.Uint32(buf[8:12]))) // #nosec G115 -- timeval の tv_usec
	return time.Unix(sec, usec*int64(time.Microsecond)), sec > 0
}
