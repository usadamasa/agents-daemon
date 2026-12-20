package modeltest

import (
	"errors"
	"os"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// pausingFS は、置き場への at 回目の操作の直前で止まる FS。1 つの goroutine だけが使う。
type pausingFS struct {
	statefs.FS
	at, calls      int
	paused, resume chan struct{}
}

func (f *pausingFS) step() {
	f.calls++
	if f.calls == f.at {
		close(f.paused)
		<-f.resume
	}
}

func (f *pausingFS) Open(name string) (afero.File, error) {
	f.step()
	return f.FS.Open(name)
}

func (f *pausingFS) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f.step()
	return f.FS.OpenFile(name, flag, perm)
}

func (f *pausingFS) Create(name string) (afero.File, error) {
	f.step()
	return f.FS.Create(name)
}

func (f *pausingFS) Stat(name string) (os.FileInfo, error) {
	f.step()
	return f.FS.Stat(name)
}

func (f *pausingFS) Mkdir(name string, perm os.FileMode) error {
	f.step()
	return f.FS.Mkdir(name, perm)
}

func (f *pausingFS) MkdirAll(path string, perm os.FileMode) error {
	f.step()
	return f.FS.MkdirAll(path, perm)
}

func (f *pausingFS) Rename(oldname, newname string) error {
	f.step()
	return f.FS.Rename(oldname, newname)
}

func (f *pausingFS) Remove(name string) error {
	f.step()
	return f.FS.Remove(name)
}

func (f *pausingFS) RemoveAll(path string) error {
	f.step()
	return f.FS.RemoveAll(path)
}

func (f *pausingFS) Chtimes(name string, atime, mtime time.Time) error {
	f.step()
	return f.FS.Chtimes(name, atime, mtime)
}

func (f *pausingFS) Link(oldname, newname string) error {
	f.step()
	return f.FS.Link(oldname, newname)
}

func (f *pausingFS) Lock(path string, mode statefs.Mode) (statefs.Held, error) {
	f.step()
	return f.FS.Lock(path, mode)
}

func (f *pausingFS) TryLock(path string) (statefs.Held, error) {
	f.step()
	return f.FS.TryLock(path)
}

// waitingFS は、排他の lock を待ち始めたことを知らせる FS。止めた相手を再開する時機を決めるためだけに使い、動きの正誤には
// 使わない。
type waitingFS struct {
	statefs.FS
	blocked chan struct{}
}

func (f *waitingFS) Lock(path string, mode statefs.Mode) (statefs.Held, error) {
	if mode != statefs.Exclusive {
		return f.FS.Lock(path, mode)
	}
	held, err := f.TryLock(path)
	if !errors.Is(err, statefs.ErrLocked) {
		return held, err
	}
	select {
	case f.blocked <- struct{}{}:
	default:
	}
	return f.FS.Lock(path, mode)
}
