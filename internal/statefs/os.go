package statefs

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/spf13/afero"
)

// OS は実際のファイルシステムの FS を返す。lock は flock で、同じファイルを開いたプロセスの間で排他になる。
func OS() FS {
	return osFS{Fs: afero.NewOsFs()}
}

type osFS struct {
	afero.Fs
}

func (osFS) Lock(path string, mode Mode) (Held, error) {
	how := syscall.LOCK_SH
	if mode == Exclusive {
		how = syscall.LOCK_EX
	}
	h, err := flock(path, how)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (osFS) TryLock(path string) (Held, error) {
	h, err := flock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrLocked
	}
	if err != nil {
		return nil, err
	}
	return h, nil
}

// osHeld は OS の FS の lock。
type osHeld struct {
	file *os.File
}

// Unlock は file を閉じて lock を離す。
func (h *osHeld) Unlock() error {
	return h.file.Close()
}

// flock は path を開いて flock する。ディレクトリはそのまま開き、ファイルは無ければ作る。
func flock(path string, how int) (*osHeld, error) {
	f, err := openLockTarget(path)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), how) // #nosec G115 -- fd は小さい非負の整数
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s の lock を取れません: %w", path, err)
	}
	return &osHeld{file: f}, nil
}

func openLockTarget(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return os.Open(path) // #nosec G304 -- 呼び出し元が state 配下のパスを渡す
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- 呼び出し元が state 配下のパスを渡す
}

func (osFS) Link(oldname, newname string) error {
	return os.Link(oldname, newname)
}

func (osFS) SameFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b)
}

func (osFS) ChangeTime(info os.FileInfo) time.Time {
	return changeTime(info)
}
