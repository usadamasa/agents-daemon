package harvest

import (
	"os"
	"syscall"
	"time"
)

// changeTime は info の inode の変更時刻 (ctime) を返す。取れなければゼロ値。
func changeTime(info os.FileInfo) time.Time {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}
	}
	return time.Unix(st.Ctimespec.Unix())
}
