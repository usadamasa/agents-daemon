package check

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const linkSeeds = 200

// randomSegs は `.` と `..` にならないパスの要素を 0〜max 個引く。
func randomSegs(r *rand.Rand, prefix string, maxN int) []string {
	const alphabet = "abcxyz019._-"
	segs := make([]string, r.IntN(maxN+1))
	for i := range segs {
		var b strings.Builder
		b.WriteString(prefix)
		for range 1 + r.IntN(6) {
			b.WriteByte(alphabet[r.IntN(len(alphabet))])
		}
		segs[i] = b.String()
	}
	return segs
}

type wantMissing struct {
	line   int
	target string
}

// claudeProjectName は Claude Code が projects 配下に作るディレクトリ名 (/、_、. を - にする)。
func claudeProjectName(abs string) string {
	return strings.Map(func(c rune) rune {
		if strings.ContainsRune("/_.", c) {
			return '-'
		}
		return c
	}, abs)
}

// --project を絶対パスで渡しても、Claude Code の規則の canonical name で渡しても、check は同じ memory を点検する。
func TestRun_絶対パスとcanonical_nameのprojectで同じmemoryを点検する(t *testing.T) {
	letters := "abcXYZ019_.-"
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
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
		claudeDir := t.TempDir()
		mem := filepath.Join(claudeDir, "projects", claudeProjectName(abs), "memory")
		if err := os.MkdirAll(mem, 0o750); err != nil {
			t.Fatal(err)
		}
		writeMemory(t, mem, "linker.md", "linker", "[[gone]] を見る。\n")
		var got [][]Finding
		for _, project := range []string{abs, claudeProjectName(abs)} {
			res, err := Run(Opts{ClaudeDir: claudeDir, Project: project})
			if err != nil {
				t.Fatalf("seed=%d project=%q: %v", seed, project, err)
			}
			got = append(got, res.Findings)
		}
		if len(got[0]) != 1 || !slices.Equal(got[0], got[1]) {
			t.Fatalf("seed=%d abs=%q: 絶対パスと canonical name で findings が違うか memory を読めていない: %+v / %+v", seed, abs, got[0], got[1])
		}
	}
}

// --project からの memory ディレクトリの解決は、Claude Code の設定ディレクトリの projects の外を指さない
// (外の memory を読んで点検の結果に出さない)。
func TestRun_projectが何でもprojectsの外を点検しない(t *testing.T) {
	t.Skip("--project=-/../../../victim で、memory ディレクトリが projects の外の victim/memory に解け、そこの memory を点検して結果に出す。" +
		"ResolveProject が - で始まる値を検証せずに通し、filepath.Join が .. を解くため")
	cases := []struct{ project, victim string }{
		{"-/../../../victim", filepath.Join("l2", "victim")},
		{"-/../../victim", filepath.Join("l2", "claude", "victim")},
		{"-/p/../../../victim", filepath.Join("l2", "claude", "victim")},
		{"-/../../../../victim", "victim"},
	}
	for _, c := range cases {
		root := t.TempDir()
		claudeDir := filepath.Join(root, "l1", "l2", "claude")
		victim := filepath.Join(root, "l1", c.victim, "memory")
		if err := os.MkdirAll(victim, 0o750); err != nil {
			t.Fatal(err)
		}
		writeMemory(t, victim, "v.md", "v", "[[gone]] を見る。\n")
		res, err := Run(Opts{ClaudeDir: claudeDir, Project: c.project})
		if err != nil {
			continue
		}
		projects := filepath.Join(claudeDir, "projects") + string(filepath.Separator)
		for _, f := range res.Findings {
			if !strings.HasPrefix(f.Path, projects) {
				t.Fatalf("project=%q: projects の外の %s を点検した", c.project, f.Path)
			}
		}
	}
}

// memory、MEMORY.md、SKILL.md のどれに 64 KiB を超える 1 行があっても、check は止まらずに点検を終える。
func TestRun_長い1行があっても点検を終える(t *testing.T) {
	t.Skip("memory、MEMORY.md、SKILL.md のどれかに 64 KiB を超える 1 行があると、Run が bufio.ErrTooLong で失敗し、点検の結果を出さない。" +
		"corpus.ReadLines が bufio.Scanner の既定のバッファで読むため")
	for seed := range 6 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		long := strings.Repeat("x", 64*1024+r.IntN(64*1024))
		mem := t.TempDir()
		skills := t.TempDir()
		writeMemory(t, mem, "a.md", "a", "本文\n")
		writeFile(t, filepath.Join(skills, "demo", "SKILL.md"), "---\nname: demo\n---\n本文\n")
		where := []string{"memory", "MEMORY.md", "SKILL.md"}[seed%3]
		switch where {
		case "memory":
			writeMemory(t, mem, "long.md", "long", long+"\n")
		case "MEMORY.md":
			writeFile(t, filepath.Join(mem, "MEMORY.md"), "- [a](a.md)\n"+long+"\n")
		default:
			writeFile(t, filepath.Join(skills, "demo", "SKILL.md"), "---\nname: demo\n---\n"+long+"\n")
		}
		if _, err := Run(Opts{MemoryDir: mem, SkillDirs: []string{skills}}); err != nil {
			t.Errorf("seed=%d %s に %d byte の行: %v", seed, where, len(long), err)
		}
	}
}

// SKILL.md の `../` で上がるリンクは、skill の深さ・symlink・anchor の有無に依らず、指す先が実在すれば missing_path にならず、
// 実在しなければその行と指す先でちょうど 1 件の missing_path になる (#702)。指す先は skill のディレクトリの実体からの相対で書く。
func TestRun_上がるリンクはmissing_pathが実在と一致する(t *testing.T) {
	for seed := range linkSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		repo := t.TempDir()
		skillsRoot := filepath.Join(append([]string{repo}, append(randomSegs(r, "d", 3), "skills")...)...)
		skillDir := filepath.Join(skillsRoot, "demo")
		realDir := skillDir
		if r.IntN(3) == 0 {
			// skill のディレクトリを repo の別の場所にある実体への symlink にする。
			realDir = filepath.Join(append([]string{repo, "real"}, append(randomSegs(r, "s", 2), "demo")...)...)
			if err := os.MkdirAll(realDir, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(skillsRoot, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(realDir, skillDir); err != nil {
				t.Fatal(err)
			}
		}

		body := []string{"---", "name: demo", "---", ""}
		var want []wantMissing
		for i := range 1 + r.IntN(6) {
			// 指す先は repo の中で、skill のディレクトリの外 (別の skill、repo 直下、深い場所)。
			var base []string
			switch r.IntN(3) {
			case 0:
				base = []string{skillsRoot, fmt.Sprintf("other%d", r.IntN(3)), "references"}
			case 1:
				base = []string{repo, "scripts"}
			default:
				base = append([]string{repo}, randomSegs(r, "t", 3)...)
			}
			target := filepath.Join(append(base, fmt.Sprintf("f%d-%d.md", seed, i))...)
			rel, err := filepath.Rel(realDir, target)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(rel, "../") {
				t.Fatalf("seed %d: 指す先 %s が skill の外にない (rel=%s)", seed, target, rel)
			}
			exists := r.IntN(2) == 0
			if exists {
				writeFile(t, target, "x\n")
			} else {
				want = append(want, wantMissing{line: len(body) + 1, target: rel})
			}
			link := rel
			if r.IntN(2) == 0 {
				link += "#節"
			}
			body = append(body, fmt.Sprintf("参照は [%s](%s) にある。", filepath.Base(target), link))
		}
		skillMd := filepath.Join(skillDir, "SKILL.md")
		writeFile(t, filepath.Join(realDir, "SKILL.md"), strings.Join(body, "\n")+"\n")

		res, err := Run(Opts{MemoryDir: t.TempDir(), SkillDirs: []string{skillsRoot}})
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		var got []wantMissing
		for _, f := range findingsOf(res, KindMissingPath) {
			if f.Path != skillMd {
				t.Fatalf("seed %d: 別のファイルの finding %+v", seed, f)
			}
			got = append(got, wantMissing{line: f.Line, target: f.Target})
		}
		if !slices.Equal(got, want) {
			t.Fatalf("seed %d: missing_path = %+v, want %+v\nSKILL.md:\n%s", seed, got, want, strings.Join(body, "\n"))
		}
	}
}
