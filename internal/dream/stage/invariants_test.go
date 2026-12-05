package stage

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

const projectSeeds = 300

// randomAbsProject は区切り・`_`・`.`・`-` を含みうる絶対パスを引く。`.` だけの要素は作らない。
func randomAbsProject(r *rand.Rand) string {
	const alphabet = "abcXYZ019_.-"
	segs := make([]string, 1+r.IntN(5))
	for i := range segs {
		var b strings.Builder
		b.WriteByte("abcXYZ019"[r.IntN(9)])
		for range r.IntN(8) {
			b.WriteByte(alphabet[r.IntN(len(alphabet))])
		}
		segs[i] = b.String()
	}
	return "/" + strings.Join(segs, "/")
}

// escapingPath は "/" で始まり、.. を ups 個と普通の要素を混ぜたパスの形の文字列を引く。
func escapingPath(r *rand.Rand, ups int) string {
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

// stage が作るファイルとディレクトリは、どの --project と --date でも cwd/tmp/dream (とその親の cwd/tmp) の中だけになる。
func TestRun_projectとdateが何でもレポートをtmp_dreamの外へ書かない(t *testing.T) {
	check := func(t *testing.T, project, date string) {
		t.Helper()
		// FS の根から全体を見るので、root の外 (FS の根まで) にできたものも拾う。
		fsys := statefsmem.New()
		root := "/root"
		cwd := filepath.Join(root, "l1", "l2", "l3", "l4", "cwd")
		if err := fsys.MkdirAll(cwd, 0o750); err != nil {
			t.Fatal(err)
		}
		before := map[string]bool{}
		walk := func() map[string]bool {
			out := map[string]bool{}
			if err := afero.Walk(fsys, "/", func(p string, _ fs.FileInfo, err error) error {
				out[p] = true
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return out
		}
		for p := range walk() {
			before[p] = true
		}
		_, _ = Run(Opts{FS: fsys, Project: project, Date: date, CandidatesFile: filepath.Join(root, "none.jsonl"), Cwd: cwd})
		tmp := filepath.Join(cwd, "tmp")
		dreamDir := filepath.Join(tmp, "dream")
		for p := range walk() {
			if before[p] || p == tmp || p == dreamDir || strings.HasPrefix(p, dreamDir+string(filepath.Separator)) {
				continue
			}
			t.Fatalf("project=%q date=%q: cwd/tmp/dream の外に %s ができた", project, date, p)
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
			project = "-" + escapingPath(r, pUps)
		}
		date := "2026-01-01"
		if r.IntN(2) == 0 {
			date = escapingPath(r, dUps)
		}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, project, date) })
	}
}

// mine が書いた candidates を、stage は --project を絶対パスで渡しても mine と同じ規則の名前で渡しても同じ project として引く (#703)。
func TestRun_絶対パスとcanonical_nameの_projectで同じcandidatesを引く(t *testing.T) {
	const date = "2026-11-21"
	for seed := range projectSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		abs := randomAbsProject(r)
		// mine は --project をこの関数で解いてから candidates の置き場を決める。
		mined, err := dream.ResolveProject(abs, "")
		if err != nil {
			t.Fatalf("seed %d abs=%q: %v", seed, abs, err)
		}
		fsys := statefsmem.New()
		stateDir := "/state"
		n := 1 + r.IntN(4)
		cands := make([]candidates.Candidate, n)
		for i := range cands {
			cands[i] = candidates.Candidate{ID: fmt.Sprintf("dream-candidate-%d", i), Kind: candidates.KindSkillBody}
		}
		if err := candidates.Write(fsys, candidates.Path(stateDir, mined, date), cands); err != nil {
			t.Fatal(err)
		}
		var got []Summary
		for i, project := range []string{abs, mined} {
			cwd := fmt.Sprintf("/cwd%d", i)
			sum, err := Run(Opts{FS: fsys, Project: project, Date: date, StateDir: stateDir, Cwd: cwd})
			if err != nil {
				t.Fatalf("seed %d project=%q: %v", seed, project, err)
			}
			if sum.Project != mined || sum.Candidates != n {
				t.Fatalf("seed %d project=%q: summary = %+v, want project %q と %d 件", seed, project, sum, mined, n)
			}
			sum.Report = strings.TrimPrefix(sum.Report, cwd)
			got = append(got, sum)
		}
		if got[0] != got[1] {
			t.Fatalf("seed %d abs=%q: 絶対パスと canonical name で summary が違う: %+v / %+v", seed, abs, got[0], got[1])
		}
	}
}
