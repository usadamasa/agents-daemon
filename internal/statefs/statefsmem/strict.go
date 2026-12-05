package statefsmem

import (
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/afero"
	"github.com/spf13/afero/mem"
)

// strict は afero.MemMapFs のうち、ストアが頼る挙動で OS と食い違う箇所を OS に合わせる。
// 食い違いは statefs の契約のテストが拾う。
//   - 親のディレクトリが無いパスへのファイルの作成とディレクトリへの rename は os.ErrNotExist (MemMapFs は親を作る)
//   - 空でないディレクトリの Remove は失敗する (MemMapFs は消す)
//   - O_APPEND で開いた書き手は、書くたびに末尾へ追記する (MemMapFs は開いたときの末尾から書き、別の書き手の行を上書きする)
//   - Stat と Readdir の結果は読んだ時点の写し (MemMapFs はファイルの実体を指し、後の Rename や書き込みで名前と中身が変わる)
//
// 確かめてから変える操作 (作成、Mkdir、Rename、Remove) は treeMu の中で行い、OS の 1 回の system call と同じく
// 原子的にする。外すと、空と確かめたディレクトリの Remove の間に作られたファイルが親を失う。
type strict struct {
	*afero.MemMapFs
	treeMu   sync.Mutex
	appendMu sync.Mutex
}

func (s *strict) parentExists(op, name string) error {
	parent := filepath.Dir(filepath.Clean(name))
	info, err := s.Stat(parent)
	if err != nil {
		return &os.PathError{Op: op, Path: name, Err: os.ErrNotExist}
	}
	if !info.IsDir() {
		return &os.PathError{Op: op, Path: name, Err: syscall.ENOTDIR}
	}
	return nil
}

func (s *strict) Create(name string) (afero.File, error) {
	return s.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
}

func (s *strict) Open(name string) (afero.File, error) {
	return s.OpenFile(name, os.O_RDONLY, 0)
}

func (s *strict) Stat(name string) (os.FileInfo, error) {
	info, err := s.MemMapFs.Stat(name)
	if err != nil {
		return nil, err
	}
	return snapshot(info), nil
}

func (s *strict) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	if flag&os.O_CREATE != 0 {
		s.treeMu.Lock()
		defer s.treeMu.Unlock()
		if _, err := s.Stat(name); err != nil {
			if err := s.parentExists("open", name); err != nil {
				return nil, err
			}
		}
	}
	if flag&os.O_APPEND != 0 {
		// MemMapFs は O_APPEND で開くときに末尾へ Seek して大きさを読む。追記と同じ appendMu の中で読む。
		s.appendMu.Lock()
		defer s.appendMu.Unlock()
	}
	opened, err := s.MemMapFs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	var f afero.File = &snapFile{File: opened, treeMu: &s.treeMu}
	if flag&os.O_APPEND != 0 {
		f = &appendFile{File: f, mu: &s.appendMu}
	}
	return f, nil
}

func (s *strict) Mkdir(name string, perm os.FileMode) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	if err := s.parentExists("mkdir", name); err != nil {
		return err
	}
	return s.MemMapFs.Mkdir(name, perm)
}

func (s *strict) MkdirAll(path string, perm os.FileMode) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	return s.MemMapFs.MkdirAll(path, perm)
}

func (s *strict) RemoveAll(path string) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	return s.MemMapFs.RemoveAll(path)
}

func (s *strict) Rename(oldname, newname string) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	if _, err := s.Stat(oldname); err != nil {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: os.ErrNotExist}
	}
	if err := s.parentExists("rename", newname); err != nil {
		return err
	}
	return s.MemMapFs.Rename(oldname, newname)
}

func (s *strict) Remove(name string) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	info, err := s.Stat(name)
	if err == nil && info.IsDir() {
		entries, err := afero.ReadDir(s.MemMapFs, name)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return &os.PathError{Op: "remove", Path: name, Err: syscall.ENOTEMPTY}
		}
	}
	return s.MemMapFs.Remove(name)
}

// snapFile は Stat と Readdir の結果を写しにする。Readdir は treeMu の中で写し、途中の Rename を見せない。
type snapFile struct {
	afero.File
	treeMu *sync.Mutex
}

func (f *snapFile) Stat() (os.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return snapshot(info), nil
}

func (f *snapFile) Readdir(count int) ([]os.FileInfo, error) {
	f.treeMu.Lock()
	defer f.treeMu.Unlock()
	infos, err := f.File.Readdir(count)
	for i, info := range infos {
		infos[i] = snapshot(info)
	}
	return infos, err
}

func (f *snapFile) Readdirnames(n int) ([]string, error) {
	infos, err := f.Readdir(n)
	names := make([]string, len(infos))
	for i, info := range infos {
		names[i] = info.Name()
	}
	return names, err
}

// fileInfo は読んだ時点の os.FileInfo の写し。data は実体で、SameFile が inode の代わりに比べる。
type fileInfo struct {
	name    string
	size    int64
	mode    os.FileMode
	modTime time.Time
	data    *mem.FileData
}

func snapshot(info os.FileInfo) os.FileInfo {
	snap := fileInfo{name: info.Name(), size: info.Size(), mode: info.Mode(), modTime: info.ModTime()}
	if mi, ok := info.(*mem.FileInfo); ok {
		snap.data = mi.FileData
	}
	return snap
}

func (i fileInfo) Name() string       { return i.name }
func (i fileInfo) Size() int64        { return i.size }
func (i fileInfo) Mode() os.FileMode  { return i.mode }
func (i fileInfo) ModTime() time.Time { return i.modTime }
func (i fileInfo) IsDir() bool        { return i.mode.IsDir() }
func (i fileInfo) Sys() any           { return nil }

// appendFile は書くたびに末尾へ移ってから書く。FS の中の追記をまとめて直列にし、別の書き手の行を上書きしない。
type appendFile struct {
	afero.File
	mu *sync.Mutex
}

func (f *appendFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return 0, err
	}
	return f.File.Write(p)
}

func (f *appendFile) WriteString(s string) (int, error) {
	return f.Write([]byte(s))
}
