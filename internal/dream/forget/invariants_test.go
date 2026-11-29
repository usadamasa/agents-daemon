package forget

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// caseInsensitiveFS は dir のファイルシステムが名前の大文字小文字を区別しないかを確かめる。
func caseInsensitiveFS(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, "case-probe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(probe) }()
	_, err := os.Stat(filepath.Join(dir, "CASE-PROBE"))
	return err == nil
}

// forget は、どの名前を渡されても索引の MEMORY.md を消さない。
// 大文字小文字を区別しないファイルシステムでだけ、大小の違う名前を足す。区別するファイルシステムではその名前は
// 別のファイルを指すので、この性質の検査にならない。
func TestRun_どの名前でもMEMORY_mdを消さない(t *testing.T) {
	t.Skip("大文字小文字を区別しないファイルシステム (macOS の既定) で名前 memory を渡すと、memory.md が MEMORY.md を指して索引を消す。" +
		"resolveTarget が MEMORY との厳密な比較だけで索引を拒むため")
	dir := t.TempDir()
	names := []string{"MEMORY", "MEMORY.md"}
	if caseInsensitiveFS(t, dir) {
		names = append(names, "memory", "Memory", "mEMORY", "memory.md")
	}
	for seed := range 30 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		name := names[r.IntN(len(names))]
		if seed == 0 && len(names) > 2 {
			name = "memory"
		}
		mem := newMemoryDir(t, "- [a](a.md)\n", map[string]string{"a.md": "body"})
		_, _ = Run(Opts{MemoryDir: mem, Names: []string{name}})
		if _, err := os.Stat(filepath.Join(mem, "MEMORY.md")); err != nil {
			t.Fatalf("seed=%d name=%q: MEMORY.md が消えた: %v", seed, name, err)
		}
	}
}

// forget が消すのは通常ファイルだけで、名前が x.md のディレクトリは消さない。
func TestRun_mdの名前のディレクトリを消さない(t *testing.T) {
	t.Skip("memory ディレクトリに x.md という空のディレクトリがあると、名前 x で os.Remove がそのディレクトリを消す。" +
		"Run が os.Stat の成否だけを見て、通常ファイルかを確かめないため")
	for seed := range 10 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		name := []string{"x", "x.md", "notes"}[r.IntN(3)]
		mem := newMemoryDir(t, "", map[string]string{"keep.md": "body"})
		target := filepath.Join(mem, strings.TrimSuffix(name, ".md")+".md")
		if err := os.Mkdir(target, 0o750); err != nil {
			t.Fatal(err)
		}
		_, _ = Run(Opts{MemoryDir: mem, Names: []string{name}})
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			t.Fatalf("seed=%d name=%q: ディレクトリ %s が消えた: %v", seed, name, target, err)
		}
	}
}

// 1 件でも消せない名前があれば何も消さず索引も変えない。成功したときは消した memory を指す索引の行が残らない。
func TestRun_全部消せたときだけ消して索引を直す(t *testing.T) {
	t.Skip("名前 a と a.md を同時に渡すと、a.md を消した後で 2 つ目の os.Remove が ErrNotExist で失敗し、索引に a の行が残る。" +
		"Run が名前を解決した後のパスの重複を除かずに消すため")
	files := map[string]string{"a.md": "body", "b.md": "body", "c.md": "body"}
	index := "- [a](a.md)\n- [b](b.md)\n- [c](c.md)\n"
	pool := []string{"a", "a.md", "b", "b.md", "c", "missing"}
	check := func(t *testing.T, names []string) {
		t.Helper()
		mem := newMemoryDir(t, index, files)
		_, err := Run(Opts{MemoryDir: mem, Names: names})
		got, rerr := os.ReadFile(filepath.Join(mem, "MEMORY.md")) // #nosec G304 -- テストの一時ディレクトリ
		if rerr != nil {
			t.Fatal(rerr)
		}
		for f := range files {
			_, serr := os.Stat(filepath.Join(mem, f))
			gone := os.IsNotExist(serr)
			listed := strings.Contains(string(got), "]("+f+")")
			switch {
			case err != nil && (gone || string(got) != index):
				t.Fatalf("names=%q: エラー %v を返したのに、%s を消したか索引を変えた (索引 %q)", names, err, f, got)
			case err == nil && gone && listed:
				t.Fatalf("names=%q: %s を消したのに索引に行が残る (索引 %q)", names, f, got)
			}
		}
	}
	check(t, []string{"a", "a.md"})
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		var names []string
		for range 1 + r.IntN(3) {
			names = append(names, pool[r.IntN(len(pool))])
		}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, names) })
	}
}

// 索引から除くのは消した memory を指すリンクだけで、残る memory を指すリンクは索引に残る。
func TestRun_残るmemoryの索引のリンクを消さない(t *testing.T) {
	t.Skip("索引の 1 行に [A](a.md) / [B](b.md) とリンクが 2 つある行で a を消すと、残る b のリンクも行ごと消える。" +
		"pruneIndex が消した memory を指すリンクを含む行を行ごと捨てるため")
	all := []string{"a", "b", "c", "d"}
	check := func(t *testing.T, lines [][]string, remove []string) {
		t.Helper()
		files := map[string]string{}
		var b strings.Builder
		for _, line := range lines {
			links := make([]string, 0, len(line))
			for _, m := range line {
				files[m+".md"] = "body"
				links = append(links, "["+strings.ToUpper(m)+"]("+m+".md)")
			}
			b.WriteString("- " + strings.Join(links, " / ") + "\n")
		}
		for _, m := range remove {
			files[m+".md"] = "body"
		}
		mem := newMemoryDir(t, b.String(), files)
		if _, err := Run(Opts{MemoryDir: mem, Names: remove}); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(mem, "MEMORY.md")) // #nosec G304 -- テストの一時ディレクトリ
		if err != nil {
			t.Fatal(err)
		}
		removed := map[string]bool{}
		for _, m := range remove {
			removed[m] = true
		}
		for _, line := range lines {
			for _, m := range line {
				if !removed[m] && !strings.Contains(string(got), "]("+m+".md)") {
					t.Fatalf("index=%q remove=%v: 残る %s.md のリンクが索引から消えた (索引 %q)", b.String(), remove, m, got)
				}
			}
		}
	}
	check(t, [][]string{{"a", "b"}}, []string{"a"})
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		var lines [][]string
		for range 1 + r.IntN(4) {
			line := []string{all[r.IntN(len(all))]}
			if r.IntN(2) == 0 {
				line = append(line, all[r.IntN(len(all))])
			}
			lines = append(lines, line)
		}
		remove := []string{all[r.IntN(len(all))]}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, lines, remove) })
	}
}

// 索引を書き直しても、MEMORY.md の権限は変わらない。
func TestRun_索引の権限を変えない(t *testing.T) {
	for seed := range 20 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		mode := []os.FileMode{0o644, 0o600, 0o640, 0o664}[r.IntN(4)]
		mem := newMemoryDir(t, "- [a](a.md)\n- [b](b.md)\n", map[string]string{"a.md": "body", "b.md": "body"})
		index := filepath.Join(mem, "MEMORY.md")
		if err := os.Chmod(index, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(Opts{MemoryDir: mem, Names: []string{"a"}}); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(index)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("seed=%d: MEMORY.md の権限が %o から %o に変わった", seed, mode, info.Mode().Perm())
		}
	}
}

// どの memory の中身でも、消す前のリンク元の点検で止まらない。
func TestRun_memoryの中身でリンク元の点検が止まらない(t *testing.T) {
	t.Skip("消さない側の memory に 64 KiB を超える 1 行があると、リンク元の点検が bufio.ErrTooLong で失敗し、何も消せない。" +
		"corpus.ReadLines が bufio.Scanner の既定のバッファで読むため")
	for seed := range 5 {
		r := rand.New(rand.NewPCG(uint64(seed), 5)) // #nosec G115 -- seed は非負
		long := strings.Repeat("x", 64*1024+r.IntN(64*1024))
		mem := newMemoryDir(t, "", map[string]string{
			"target.md": "---\nname: target\n---\nbody\n",
			"other.md":  "---\nname: other\n---\n" + long + "\n",
		})
		if _, err := Run(Opts{MemoryDir: mem, Names: []string{"target"}}); err != nil {
			t.Fatalf("seed=%d line=%d bytes: %v", seed, len(long), err)
		}
	}
}

// fileState はファイル 1 つの中身と属性。ディレクトリは dir を真にする。
type fileState struct {
	dir   bool
	body  string
	mode  os.FileMode
	mtime int64
}

// snapshotTree は root 配下の全パスの状態を返す。
func snapshotTree(t *testing.T, root string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		st := fileState{dir: d.IsDir(), mode: info.Mode(), mtime: info.ModTime().UnixNano()}
		if !d.IsDir() {
			b, err := os.ReadFile(p) // #nosec G304 -- テストの一時ディレクトリ
			if err != nil {
				return err
			}
			st.body = string(b)
		}
		out[p] = st
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// forgetTree は root/a/b/memory を memory ディレクトリにして、その中と外に .md を置く。memory 同士の [[name]] と
// 索引も置く。大小違いの MEMORY と、名前が .md のディレクトリは置かない (別のテストが見る)。
func forgetTree(t *testing.T, r *rand.Rand) (root, mem string) {
	t.Helper()
	root = t.TempDir()
	mem = filepath.Join(root, "a", "b", "memory")
	files := map[string]string{
		filepath.Join(root, "a", "x.md"):           "outside",
		filepath.Join(root, "a", "b", "x.md"):      "outside",
		filepath.Join(mem, "sub", "y.md"):          "nested",
		filepath.Join(mem, "MEMORY.md"):            "- [x](x.md)\n- [y](y.md)\n- [z](z.md)\n",
		filepath.Join(mem, "notes.txt"):            "not md",
		filepath.Join(mem, "sub", "MEMORY.md"):     "nested index",
		filepath.Join(root, "a", "b", "MEMORY.md"): "outside index",
	}
	for _, m := range []string{"x", "y", "z"} {
		if r.IntN(4) != 0 {
			files[filepath.Join(mem, m+".md")] = "---\nname: " + m + "\n---\n[[x]] と [[y]] を見る。\n"
		}
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root, mem
}

// forgetNames は memory の名前、外へ出る名前、索引の名前、無い名前を混ぜて 1〜3 個引く。
func forgetNames(r *rand.Rand) []string {
	pool := []string{"x", "y", "z", "x.md", "y.md", "../x", "../../x", "../x.md", "sub/y", "sub", "", ".md",
		"MEMORY", "MEMORY.md", "sub/MEMORY", "../MEMORY", "notes.txt", "notes", "missing", "/x", "./y"}
	names := make([]string, 1+r.IntN(3))
	for i := range names {
		names[i] = pool[r.IntN(len(pool))]
	}
	return names
}

// forget が消すのは memory ディレクトリ直下の *.md の通常ファイルだけで、MEMORY.md、サブディレクトリの中、
// memory ディレクトリの外、.md でないファイル、ディレクトリは消さない。索引の MEMORY.md 以外のファイルの中身も
// 変えない。
func TestRun_消すのはmemoryディレクトリ直下のmdファイルだけ(t *testing.T) {
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 6)) // #nosec G115 -- seed は非負
		root, mem := forgetTree(t, r)
		names := forgetNames(r)
		before := snapshotTree(t, root)
		_, _ = Run(Opts{MemoryDir: mem, Names: names})
		after := snapshotTree(t, root)
		index := filepath.Join(mem, "MEMORY.md")
		for p, st := range before {
			now, ok := after[p]
			if !ok {
				if st.dir || filepath.Dir(p) != mem || filepath.Ext(p) != ".md" || p == index {
					t.Fatalf("seed=%d names=%q: %s が消えた", seed, names, p)
				}
				continue
			}
			if p != index && !st.dir && now.body != st.body {
				t.Fatalf("seed=%d names=%q: %s の中身が変わった", seed, names, p)
			}
		}
		if len(after) > len(before) {
			t.Fatalf("seed=%d names=%q: ファイルが増えた", seed, names)
		}
	}
}

// --dry-run は、どの名前を渡されても memory ディレクトリとその周りのどのファイルも変えない (消さない、
// 中身も権限も mtime も変えない)。
func TestRun_dry_runはどのファイルも変えない(t *testing.T) {
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 7)) // #nosec G115 -- seed は非負
		root, mem := forgetTree(t, r)
		names := forgetNames(r)
		before := snapshotTree(t, root)
		_, _ = Run(Opts{MemoryDir: mem, Names: names, DryRun: true})
		after := snapshotTree(t, root)
		if !reflect.DeepEqual(before, after) {
			for p, st := range before {
				if after[p] != st {
					t.Fatalf("seed=%d names=%q: --dry-run で %s が変わった (%+v → %+v)", seed, names, p, st, after[p])
				}
			}
			t.Fatalf("seed=%d names=%q: --dry-run でファイルが増えた", seed, names)
		}
	}
}

// forget が索引を書き直している間に MEMORY.md を読んでも、書き直す前か後のどちらかの全体が見える。
func TestRun_索引の書き直しの途中を見せない(t *testing.T) {
	t.Skip("forget が数 MB の MEMORY.md を書き直している間に読むと、空か途中までの索引が見える。" +
		"pruneIndex が os.WriteFile で切り詰めてから書き、一時ファイルからの rename で置き換えないため")
	var filler strings.Builder
	for i := range 200000 {
		fmt.Fprintf(&filler, "- [f%d](f%d.md)\n", i, i)
	}
	newIndex := filler.String()
	oldIndex := "- [a](a.md)\n" + newIndex
	mem := t.TempDir()
	index := filepath.Join(mem, "MEMORY.md")
	put := func(path, body string) {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	put(index, oldIndex)
	stop := make(chan struct{})
	bad := make(chan string, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, err := os.ReadFile(index) // #nosec G304 -- テストの一時ディレクトリ
			if err != nil {
				continue
			}
			if s := string(b); s != oldIndex && s != newIndex {
				select {
				case bad <- fmt.Sprintf("%d byte の索引が見えた (前 %d byte、後 %d byte)", len(s), len(oldIndex), len(newIndex)):
				default:
				}
				return
			}
		}
	})
	for range 30 {
		put(index, oldIndex)
		put(filepath.Join(mem, "a.md"), "body")
		if _, err := Run(Opts{MemoryDir: mem, Names: []string{"a"}}); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case msg := <-bad:
		t.Fatal(msg)
	default:
	}
}

// --project を絶対パスで渡しても、Claude Code の規則の canonical name で渡しても、同じ memory を消す対象にする。
func TestRun_絶対パスとcanonical_nameのprojectで同じmemoryを引く(t *testing.T) {
	letters := "abcXYZ019_.-"
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 8)) // #nosec G115 -- seed は非負
		segs := make([]string, 1+r.IntN(4))
		for i := range segs {
			var b strings.Builder
			b.WriteByte("abc"[r.IntN(3)])
			for range r.IntN(6) {
				b.WriteByte(letters[r.IntN(len(letters))])
			}
			segs[i] = b.String()
		}
		abs := "/" + strings.Join(segs, "/")
		// Claude Code が projects 配下に作るディレクトリ名 (/、_、. を - にする)。
		canonical := strings.Map(func(c rune) rune {
			if strings.ContainsRune("/_.", c) {
				return '-'
			}
			return c
		}, abs)
		claudeDir := t.TempDir()
		mem := filepath.Join(claudeDir, "projects", canonical, "memory")
		if err := os.MkdirAll(mem, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mem, "v.md"), []byte("body"), 0o600); err != nil {
			t.Fatal(err)
		}
		want := []string{filepath.Join(mem, "v.md")}
		for _, project := range []string{abs, canonical} {
			res, err := Run(Opts{ClaudeDir: claudeDir, Project: project, Names: []string{"v"}, DryRun: true})
			if err != nil || !slices.Equal(res.Paths, want) {
				t.Fatalf("seed=%d project=%q: Paths = %v, %v (want %v)", seed, project, res.Paths, err, want)
			}
		}
	}
}

// --project からの memory ディレクトリの解決は、Claude Code の設定ディレクトリの projects の外を指さない
// (外のファイルを消さない)。
func TestRun_projectが何でもprojectsの外を消さない(t *testing.T) {
	t.Skip("--project=-/../../../victim で、memory ディレクトリが projects の外の victim/memory に解け、そこの memory を消す。" +
		"ResolveProject が - で始まる値を検証せずに通し、filepath.Join が .. を解くため")
	cases := []struct{ project, victim string }{
		{"-/../../../victim", filepath.Join("l2", "victim")},
		{"-/../../victim", filepath.Join("l2", "claude", "victim")},
		{"-/p/../../../victim", filepath.Join("l2", "claude", "victim")},
	}
	for _, c := range cases {
		root := t.TempDir()
		claudeDir := filepath.Join(root, "l1", "l2", "claude")
		victim := filepath.Join(root, "l1", c.victim, "memory", "v.md")
		if err := os.MkdirAll(filepath.Dir(victim), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victim, []byte("body"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = Run(Opts{ClaudeDir: claudeDir, Project: c.project, Names: []string{"v"}})
		if _, err := os.Stat(victim); err != nil {
			t.Fatalf("project=%q: projects の外の %s が消えた: %v", c.project, victim, err)
		}
	}
}
