package stage

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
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
		stateDir := t.TempDir()
		n := 1 + r.IntN(4)
		cands := make([]candidates.Candidate, n)
		for i := range cands {
			cands[i] = candidates.Candidate{ID: fmt.Sprintf("dream-candidate-%d", i), Kind: candidates.KindSkillBody}
		}
		if err := candidates.Write(candidates.Path(stateDir, mined, date), cands); err != nil {
			t.Fatal(err)
		}
		var got []Summary
		for _, project := range []string{abs, mined} {
			cwd := t.TempDir()
			sum, err := Run(Opts{Project: project, Date: date, StateDir: stateDir, Cwd: cwd})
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
