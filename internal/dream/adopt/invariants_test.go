package adopt

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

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

// mine が書いた candidates を、adopt は --project を絶対パスで渡しても mine と同じ規則の名前で渡しても同じ候補として引く (#703)。
// 候補は unhomed にして、引けたことを git を使わずに「行き先未定」の拒否で確かめる。
func TestRun_絶対パスとcanonical_nameの_projectで同じ候補を引く(t *testing.T) {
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
		cand := candidates.Candidate{ID: fmt.Sprintf("dream-candidate-x-%03d", seed), Kind: candidates.KindUnhomed, MemoryPath: "/mem/x.md"}
		if err := candidates.Write(fsys, candidates.Path(stateDir, mined, date), []candidates.Candidate{cand}); err != nil {
			t.Fatal(err)
		}
		for _, project := range []string{abs, mined} {
			_, err := Run(Opts{FS: fsys, CandidateID: cand.ID, Project: project, Date: date, StateDir: stateDir, DryRun: true})
			if err == nil || !strings.Contains(err.Error(), cand.ID) || !strings.Contains(err.Error(), "行き先未定") {
				t.Fatalf("seed %d project=%q (mine の名前 %q): 候補を引けていない: %v", seed, project, mined, err)
			}
		}
	}
}
