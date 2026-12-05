// Package statefsmem はテストが使う、メモリ上の statefs.FS。go test は os を経ないファイル操作を test の入力として
// 記録しないので、ファイル操作の多いテストでも cache が当たったときの確かめ直しが軽くなる。
// ストアが頼る挙動は statefs の契約のテストが OS の実装と突き合わせる。
package statefsmem

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// New は空のメモリ上の FS を返す。lock は FS ごとに独立する。
func New() statefs.FS {
	return &memFS{Fs: &strict{MemMapFs: &afero.MemMapFs{}}, locks: map[string]*sync.RWMutex{}}
}

type memFS struct {
	afero.Fs
	mu    sync.Mutex
	locks map[string]*sync.RWMutex
}

func (m *memFS) rw(path string) *sync.RWMutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := filepath.Clean(path)
	l, ok := m.locks[key]
	if !ok {
		l = &sync.RWMutex{}
		m.locks[key] = l
	}
	return l
}

// touchLockTarget は OS の実装と同じく、lock の対象が無ければ空のファイルを作る。
func (m *memFS) touchLockTarget(path string) error {
	if _, err := m.Stat(path); err == nil {
		return nil
	}
	f, err := m.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

func (m *memFS) Lock(path string, mode statefs.Mode) (statefs.Held, error) {
	if err := m.touchLockTarget(path); err != nil {
		return nil, err
	}
	l := m.rw(path)
	if mode == statefs.Exclusive {
		l.Lock()
		return &held{unlock: l.Unlock}, nil
	}
	l.RLock()
	return &held{unlock: l.RUnlock}, nil
}

func (m *memFS) TryLock(path string) (statefs.Held, error) {
	if err := m.touchLockTarget(path); err != nil {
		return nil, err
	}
	l := m.rw(path)
	if !l.TryLock() {
		return nil, statefs.ErrLocked
	}
	return &held{unlock: l.Unlock}, nil
}

type held struct {
	once   sync.Once
	unlock func()
}

func (h *held) Unlock() error {
	h.once.Do(h.unlock)
	return nil
}

// Link は oldname の中身と mtime を写した newname を作る。メモリ上では中身を共有しないので、片方への書き込みは
// もう片方へ映らない。link の前から oldname を開いていた手が後で書いた行も newname に映らない。これに頼る性質
// (applog の Logger が退避の link に負けたまま書き続ける行) のテストは OS の FS で回す。
func (m *memFS) Link(oldname, newname string) error {
	if _, err := m.Stat(newname); err == nil {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: fs.ErrExist}
	}
	info, err := m.Stat(oldname)
	if err != nil {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: err}
	}
	data, err := afero.ReadFile(m, oldname)
	if err != nil {
		return err
	}
	if err := afero.WriteFile(m, newname, data, info.Mode().Perm()); err != nil {
		return err
	}
	return m.Chtimes(newname, info.ModTime(), info.ModTime())
}

func (m *memFS) SameFile(a, b os.FileInfo) bool {
	fa, okA := a.(fileInfo)
	fb, okB := b.(fileInfo)
	return okA && okB && fa.data != nil && fa.data == fb.data
}

// ChangeTime はメモリ上では ctime を持たないので mtime を返す。
func (m *memFS) ChangeTime(info os.FileInfo) time.Time {
	return info.ModTime()
}
