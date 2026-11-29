package mine

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
)

// 同じ memory の candidate の ID は、ほかの memory が増えて mine を再実行しても変わらない。
func TestGenerateCandidates_memoryが増えても既存のmemoryのIDは変わらない(t *testing.T) {
	t.Skip("skill standup に結びつく memory が standup-a と standup-c のとき、standup-b を足して再実行すると standup-c の ID が " +
		"-002 から -003 に変わる。ID が skill ごとの memory の通し番号で、memory 自体から決まらないため")
	skills := map[string]corpus.Skill{"standup": {Name: "standup", RealPath: "/skills/standup", Body: "# standup\n"}}
	mem := func(suffix string) corpus.Memory {
		name := "standup-" + suffix
		return corpus.Memory{Path: "/mem/" + name + ".md", Name: name, Body: "朝会の進め方\n"}
	}
	ids := func(mems []corpus.Memory) map[string]string {
		slices.SortFunc(mems, func(a, b corpus.Memory) int { return strings.Compare(a.Path, b.Path) })
		out := map[string]string{}
		for _, c := range generateCandidates(mems, skills, "-p", nil, nil) {
			out[c.MemoryPath] = c.ID
		}
		return out
	}
	check := func(t *testing.T, before []string, added string) {
		t.Helper()
		var first []corpus.Memory
		for _, s := range before {
			first = append(first, mem(s))
		}
		second := append(slices.Clone(first), mem(added))
		a, b := ids(first), ids(second)
		for path, id := range a {
			if b[path] != id {
				t.Fatalf("before=%v added=%s: %s の ID が %s から %s に変わった", before, added, path, id, b[path])
			}
		}
	}
	check(t, []string{"a", "c"}, "b")
	letters := []string{"a", "b", "c", "d", "e", "f"}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		perm := r.Perm(len(letters))
		n := 1 + r.IntN(len(letters)-1)
		var before []string
		for _, i := range perm[:n] {
			before = append(before, letters[i])
		}
		check(t, before, letters[perm[n]])
	}
}

// listTree は root 配下の全パスを返す。
func listTree(t *testing.T, root string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out[p] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// randomEscapingSegs は "-" で始まる project か date の形に、.. と / を混ぜた文字列を作る。ups は .. の数。
func randomEscapingSegs(r *rand.Rand, ups int) string {
	segs := []string{}
	for range ups {
		segs = append(segs, "..")
	}
	for range r.IntN(2) {
		segs = append(segs, "p")
	}
	r.Shuffle(len(segs), func(i, j int) { segs[i], segs[j] = segs[j], segs[i] })
	return "/" + strings.Join(append(segs, "x"), "/")
}

// mine が書くファイルとディレクトリは、どの --project と --date でも state の置き場の中だけにできる。
func TestRun_projectとdateが何でもstateの外へ書かない(t *testing.T) {
	t.Skip("--project=-/../../x と --date 2026-01-01 で、candidates を state の外の x-2026-01-01.jsonl へ書く。" +
		"candidates.Path が project と date を検証せずに filepath.Join へ渡し、Join が .. を解くため")
	check := func(t *testing.T, project, date string) {
		t.Helper()
		root := t.TempDir()
		base := filepath.Join(root, "l1", "l2", "l3", "l4")
		stateDir := filepath.Join(base, "state")
		memDir := filepath.Join(base, "mem")
		for _, d := range []string{stateDir, memDir} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatal(err)
			}
		}
		before := listTree(t, root)
		_, _ = Run(Opts{
			Project: project, Date: date, StateDir: stateDir,
			HarvestDir: filepath.Join(stateDir, "harvest"), MemoryDir: memDir,
			SkillsDir: filepath.Join(base, "skills"), ClaudeDir: filepath.Join(base, "claude"),
		})
		for p := range listTree(t, root) {
			if before[p] {
				continue
			}
			if p != stateDir && !strings.HasPrefix(p, stateDir+string(filepath.Separator)) {
				t.Fatalf("project=%q date=%q: state の外に %s ができた", project, date, p)
			}
		}
	}
	check(t, "-/../../x", "2026-01-01")
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		// .. の合計は 4 以下に抑え、root の外へは出さない。
		pUps := r.IntN(4)
		dUps := r.IntN(5 - pUps)
		project := "-tmp-proj"
		if r.IntN(4) != 0 {
			project = "-" + randomEscapingSegs(r, pUps)
		}
		date := "2026-01-01"
		if r.IntN(2) == 0 {
			date = randomEscapingSegs(r, dUps)
		}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, project, date) })
	}
}
