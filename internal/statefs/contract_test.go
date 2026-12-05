package statefs_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// 契約のテストは、本番の OS の実装とテストの Mem の実装に同じ検査を当てる。ストアが頼る挙動で Mem が OS と
// 食い違えば、上の層のテストを Mem で回しても本番の挙動を確かめたことにならない。
type impl struct {
	name string
	new  func(t *testing.T) (statefs.FS, string)
}

var impls = []impl{
	{"OS", func(t *testing.T) (statefs.FS, string) { return statefs.OS(), t.TempDir() }},
	{"Mem", func(*testing.T) (statefs.FS, string) { return statefsmem.New(), "/state" }},
}

func forEach(t *testing.T, f func(t *testing.T, fsys statefs.FS, root string)) {
	t.Helper()
	for _, im := range impls {
		t.Run(im.name, func(t *testing.T) {
			fsys, root := im.new(t)
			if err := fsys.MkdirAll(root, 0o750); err != nil {
				t.Fatal(err)
			}
			f(t, fsys, root)
		})
	}
}

func writeFile(t *testing.T, fsys statefs.FS, path, data string) {
	t.Helper()
	if err := afero.WriteFile(fsys, path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, fsys statefs.FS, path string) string {
	t.Helper()
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestContract_Renameは既存のファイルを置き換える(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		dst, src := filepath.Join(root, "a.json"), filepath.Join(root, "a.tmp")
		writeFile(t, fsys, dst, "old")
		writeFile(t, fsys, src, "new")
		if err := fsys.Rename(src, dst); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, fsys, dst); got != "new" {
			t.Errorf("置き換えた後の中身 = %q, want new", got)
		}
		if _, err := fsys.Stat(src); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("rename の元が残っている: %v", err)
		}
		entries, err := afero.ReadDir(fsys, root)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if !slices.Equal(names, []string{"a.json"}) {
			t.Errorf("ReadDir = %v, want [a.json]", names)
		}
	})
}

// 一時ファイルに書いて Rename で置き換える書き手と並行に読む読み手は、置き換えの前か後の中身を丸ごと読み、書きかけの
// 中身も「無い」も見ない (statefile の WriteFileAtomic が頼る。status.json と記録の読み手は daemon の tick と並行に読む)。
func TestContract_Renameの置き換えと並行に読む読み手は書きかけを見ない(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		dst := filepath.Join(root, "a.json")
		body := func(v int) string { return strings.Repeat(fmt.Sprintf("v%04d;", v), 512) }
		writeFile(t, fsys, dst, body(0))
		const versions = 200
		var done atomic.Bool
		var wg sync.WaitGroup
		wg.Go(func() {
			defer done.Store(true)
			for v := 1; v <= versions; v++ {
				f, err := afero.TempFile(fsys, root, ".a-*.tmp")
				if err != nil {
					t.Error(err)
					return
				}
				_, werr := io.WriteString(f, body(v))
				cerr := f.Close()
				if werr != nil || cerr != nil {
					t.Error(werr, cerr)
					return
				}
				if err := fsys.Rename(f.Name(), dst); err != nil {
					t.Error(err)
					return
				}
			}
		})
		for range 4 {
			wg.Go(func() {
				for !done.Load() {
					data, err := afero.ReadFile(fsys, dst)
					if err != nil {
						t.Errorf("置き換えの途中で読めない: %v", err)
						return
					}
					var v int
					if _, err := fmt.Sscanf(string(data), "v%04d;", &v); err != nil || string(data) != body(v) {
						t.Errorf("書きかけの中身を読んだ (%d バイト)", len(data))
						return
					}
				}
			})
		}
		wg.Wait()
	})
}

func TestContract_無いパスはErrNotExist(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		missing := filepath.Join(root, "missing")
		checks := map[string]error{
			"Stat":     func() error { _, err := fsys.Stat(missing); return err }(),
			"Open":     func() error { _, err := fsys.Open(missing); return err }(),
			"ReadFile": func() error { _, err := afero.ReadFile(fsys, missing); return err }(),
			"ReadDir":  func() error { _, err := afero.ReadDir(fsys, missing); return err }(),
			"Remove":   fsys.Remove(missing),
			"Chtimes":  fsys.Chtimes(missing, time.Now(), time.Now()),
			"Rename":   fsys.Rename(missing, filepath.Join(root, "x")),
		}
		for op, err := range checks {
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s(無いパス) = %v, want os.ErrNotExist", op, err)
			}
		}
		if err := fsys.RemoveAll(missing); err != nil {
			t.Errorf("RemoveAll(無いパス) = %v, want nil", err)
		}
	})
}

func TestContract_Removeは空でないディレクトリを消さない(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		dir := filepath.Join(root, "d")
		if err := fsys.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		writeFile(t, fsys, filepath.Join(dir, "f"), "x")
		if err := fsys.Remove(dir); err == nil {
			t.Error("空でないディレクトリの Remove が成功した")
		}
		if got := readFile(t, fsys, filepath.Join(dir, "f")); got != "x" {
			t.Errorf("中のファイルが変わった: %q", got)
		}
	})
}

func TestContract_WriteFileは親ディレクトリが無ければ失敗する(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		err := afero.WriteFile(fsys, filepath.Join(root, "no", "f"), []byte("x"), 0o600)
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("親の無い WriteFile = %v, want os.ErrNotExist", err)
		}
	})
}

func TestContract_ReadDirは名前の順(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		for _, n := range []string{"c", "a", "b"} {
			writeFile(t, fsys, filepath.Join(root, n), n)
		}
		if err := fsys.MkdirAll(filepath.Join(root, "d"), 0o750); err != nil {
			t.Fatal(err)
		}
		entries, err := afero.ReadDir(fsys, root)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, fmt.Sprintf("%s:%v", e.Name(), e.IsDir()))
		}
		if want := []string{"a:false", "b:false", "c:false", "d:true"}; !slices.Equal(names, want) {
			t.Errorf("ReadDir = %v, want %v", names, want)
		}
	})
}

// ReadDir が返した名前と大きさは読んだ時点のもので、後の rename や書き込みで変わらない。変わると、書き手が一時ファイルを
// rename で置いた直後の読み手に同じ名前が 2 つ見える。
func TestContract_ReadDirの結果は後の変更で変わらない(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		dst, src := filepath.Join(root, "a.json"), filepath.Join(root, ".a.tmp")
		writeFile(t, fsys, dst, "old")
		writeFile(t, fsys, src, "newer")
		entries, err := afero.ReadDir(fsys, root)
		if err != nil {
			t.Fatal(err)
		}
		if err := fsys.Rename(src, dst); err != nil {
			t.Fatal(err)
		}
		writeFile(t, fsys, dst, "newest!")
		var got []string
		for _, e := range entries {
			got = append(got, fmt.Sprintf("%s:%d", e.Name(), e.Size()))
		}
		if want := []string{".a.tmp:5", "a.json:3"}; !slices.Equal(got, want) {
			t.Errorf("ReadDir の結果が後から %v になった, want %v", got, want)
		}
	})
}

func TestContract_mtime(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		path := filepath.Join(root, "f")
		before := time.Now().Add(-time.Second)
		writeFile(t, fsys, path, "x")
		info, err := fsys.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.ModTime().Before(before) || info.ModTime().After(time.Now().Add(time.Second)) {
			t.Errorf("書いた直後の mtime %v が今でない", info.ModTime())
		}
		want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		if err := fsys.Chtimes(path, want, want); err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(root, "g")
		writeFile(t, fsys, src, "y")
		if err := fsys.Chtimes(src, want, want); err != nil {
			t.Fatal(err)
		}
		if err := fsys.Rename(src, filepath.Join(root, "h")); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{path, filepath.Join(root, "h")} {
			info, err := fsys.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(want) {
				t.Errorf("%s の mtime = %v, want %v", filepath.Base(p), info.ModTime(), want)
			}
		}
	})
}

func TestContract_O_APPENDは2つの書き手の行を両方残す(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		path := filepath.Join(root, "log")
		open := func() afero.File {
			f, err := fsys.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
		a, b := open(), open()
		for _, w := range []struct {
			f afero.File
			s string
		}{{a, "1\n"}, {b, "2\n"}, {a, "3\n"}} {
			if _, err := io.WriteString(w.f, w.s); err != nil {
				t.Fatal(err)
			}
		}
		_ = a.Close()
		_ = b.Close()
		if got := readFile(t, fsys, path); got != "1\n2\n3\n" {
			t.Errorf("追記の結果 = %q, want 1 2 3", got)
		}
	})
}

// 開くのと書くのが並行に交錯しても、どの書き手の行も残る (applog の Logger は短命の CLI ごとに開いて 1 行書く)。
func TestContract_O_APPENDは並行に開いて書いても行を失わない(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		path := filepath.Join(root, "log")
		const writers, lines = 8, 50
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				f, err := fsys.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = f.Close() }()
				for j := range lines {
					if _, err := io.WriteString(f, fmt.Sprintf("line-%d-%d\n", i, j)); err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()
		got := readFile(t, fsys, path)
		for i := range writers {
			for j := range lines {
				if want := fmt.Sprintf("line-%d-%d\n", i, j); !strings.Contains(got, want) {
					t.Errorf("%q が残っていない", want)
				}
			}
		}
	})
}

func TestContract_TempFileは並行でも名前が重ならない(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		const n = 64
		names := make([]string, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				f, err := afero.TempFile(fsys, root, ".x-*.tmp")
				if err != nil {
					t.Error(err)
					return
				}
				names[i] = f.Name()
				_ = f.Close()
			})
		}
		wg.Wait()
		slices.Sort(names)
		if len(slices.Compact(names)) != n {
			t.Errorf("TempFile の名前が重なった: %v", names)
		}
	})
}

func TestContract_Lockの排他は同時に1つだけが持つ(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		path := filepath.Join(root, ".lock")
		var holders, maxHolders atomic.Int32
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				held, err := fsys.Lock(path, statefs.Exclusive)
				if err != nil {
					t.Error(err)
					return
				}
				h := holders.Add(1)
				for {
					m := maxHolders.Load()
					if h <= m || maxHolders.CompareAndSwap(m, h) {
						break
					}
				}
				time.Sleep(time.Millisecond)
				holders.Add(-1)
				if err := held.Unlock(); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if got := maxHolders.Load(); got != 1 {
			t.Errorf("排他の lock を同時に %d 個が持った", got)
		}
		if _, err := fsys.Stat(path); err != nil {
			t.Errorf("lock のファイルが無い: %v", err)
		}
	})
}

func TestContract_共有のLockは同時に持て排他を待たせる(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		// ディレクトリそのものも lock の対象にできる。
		path := root
		a, err := fsys.Lock(path, statefs.Shared)
		if err != nil {
			t.Fatal(err)
		}
		b, err := fsys.Lock(path, statefs.Shared)
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan struct{})
		go func() {
			held, err := fsys.Lock(path, statefs.Exclusive)
			if err != nil {
				t.Error(err)
			} else {
				_ = held.Unlock()
			}
			close(got)
		}()
		select {
		case <-got:
			t.Fatal("共有の lock が持たれている間に排他の lock を取れた")
		case <-time.After(50 * time.Millisecond):
		}
		_ = a.Unlock()
		_ = b.Unlock()
		select {
		case <-got:
		case <-time.After(5 * time.Second):
			t.Fatal("共有の lock を全部離しても排他の lock を取れない")
		}
	})
}

func TestContract_TryLockは持たれていればErrLocked(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		path := filepath.Join(root, "daemon.lock")
		held, err := fsys.TryLock(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fsys.TryLock(path); !errors.Is(err, statefs.ErrLocked) {
			t.Errorf("持たれている lock の TryLock = %v, want ErrLocked", err)
		}
		if err := held.Unlock(); err != nil {
			t.Fatal(err)
		}
		again, err := fsys.TryLock(path)
		if err != nil {
			t.Fatalf("離した後の TryLock = %v", err)
		}
		_ = again.Unlock()
	})
}

func TestContract_Linkは同じ中身の別名を作る(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		old, link := filepath.Join(root, "a.log"), filepath.Join(root, "a-2026-01-01.log")
		writeFile(t, fsys, old, "x")
		if err := fsys.Link(old, link); err != nil {
			t.Fatal(err)
		}
		if err := fsys.Link(old, link); !errors.Is(err, os.ErrExist) {
			t.Errorf("既にある名前への Link = %v, want os.ErrExist", err)
		}
		if err := fsys.Remove(old); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, fsys, link); got != "x" {
			t.Errorf("元を消した後の別名の中身 = %q, want x", got)
		}
	})
}

func TestContract_SameFileとChangeTime(t *testing.T) {
	forEach(t, func(t *testing.T, fsys statefs.FS, root string) {
		a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
		before := time.Now().Add(-time.Second)
		writeFile(t, fsys, a, "x")
		writeFile(t, fsys, b, "x")
		ia1, _ := fsys.Stat(a)
		ia2, _ := fsys.Stat(a)
		ib, _ := fsys.Stat(b)
		if !fsys.SameFile(ia1, ia2) {
			t.Error("同じファイルの Stat を SameFile が別とした")
		}
		if fsys.SameFile(ia1, ib) {
			t.Error("別のファイルを SameFile が同じとした")
		}
		if ct := fsys.ChangeTime(ia1); ct.Before(before) || ct.After(time.Now().Add(time.Second)) {
			t.Errorf("書いた直後の ChangeTime %v が今でない", ct)
		}
	})
}
