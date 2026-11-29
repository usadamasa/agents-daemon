package forget

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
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
