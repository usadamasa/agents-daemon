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
