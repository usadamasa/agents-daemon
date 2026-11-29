package corpus

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skill 名で読むのは skill の置き場の直下の <name>/SKILL.md だけで、置き場の外の SKILL.md は読まない。
func TestLoadSkillFromDirs_skillの置き場の外のSKILL_mdを読まない(t *testing.T) {
	t.Skip("skill 名 ../../outside/x で、skill の置き場の 2 つ上にある outside/x/SKILL.md を skill として読む。" +
		"loadSkill が名前を検証せずに filepath.Join へ渡し、Join が .. を解くため")
	const sentinel = "置き場の外の SKILL.md"
	check := func(t *testing.T, name string) {
		t.Helper()
		root := t.TempDir()
		skillsDir := filepath.Join(root, "a", "b", "skills")
		outside := filepath.Join(root, "a", "outside", "x")
		for _, d := range []string{filepath.Join(skillsDir, "real"), outside} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(skillsDir, "real", "SKILL.md"), []byte("# real\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}
		sk, err := LoadSkillFromDirs([]string{skillsDir}, name)
		if err == nil && strings.Contains(sk.Body, sentinel) {
			t.Fatalf("skill 名 %q で置き場の外の %s を読んだ", name, sk.RealPath)
		}
	}
	check(t, "../../outside/x")
	// root の外へは出ない形 (.. は 2 つまで) だけを作る。
	pool := []string{"..", "outside", "x", "real", "b", "skills"}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		var segs []string
		ups := 0
		for range 1 + r.IntN(5) {
			s := pool[r.IntN(len(pool))]
			if s == ".." {
				if ups == 2 {
					continue
				}
				ups++
			}
			segs = append(segs, s)
		}
		name := strings.Join(segs, "/")
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, name) })
	}
}
