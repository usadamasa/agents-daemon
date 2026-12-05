package adopt

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func TestRun_RejectsUnhomedCandidate(t *testing.T) {
	// unhomed は行き先が決まっていない候補｡branch を切る前に拒否する｡
	fsys := statefsmem.New()
	candFile := "/state/candidates.jsonl"
	cands := []candidates.Candidate{
		{
			ID:         "dream-candidate-unhomed-feedback-random-001",
			Kind:       "unhomed",
			MemoryPath: "/mem/x.md",
			Confidence: "unknown",
		},
	}
	if err := candidates.Write(fsys, candFile, cands); err != nil {
		t.Fatalf("candidates.Write: %v", err)
	}

	_, err := Run(Opts{
		FS:             fsys,
		CandidateID:    cands[0].ID,
		CandidatesFile: candFile,
		DryRun:         true,
	})
	if err == nil {
		t.Fatal("unhomed 候補が受理された; 拒否されるべき")
	}
	if !strings.Contains(err.Error(), "unhomed") {
		t.Errorf("エラーが理由を示していない: %v", err)
	}
}

// --project は mine と同じく絶対パスも受け、canonical name に直してから candidates を引く (#703)。
func TestRun_絶対パスの_projectでcandidatesを引く(t *testing.T) {
	fsys := statefsmem.New()
	stateDir := "/state"
	cand := candidates.Candidate{ID: "dream-candidate-x-001", Kind: "unhomed", MemoryPath: "/mem/x.md"}
	if err := candidates.Write(fsys, candidates.Path(stateDir, "-tmp-fxproj", "2026-11-21"), []candidates.Candidate{cand}); err != nil {
		t.Fatal(err)
	}
	_, err := Run(Opts{FS: fsys, CandidateID: cand.ID, Project: "/tmp/fxproj", Date: "2026-11-21", StateDir: stateDir, DryRun: true})
	// 候補を引けたら unhomed で拒まれる。引けなければ読み込みの失敗になる。
	if err == nil || !strings.Contains(err.Error(), "行き先未定") {
		t.Fatalf("絶対パスの --project で候補を引けていない: %v", err)
	}
}

// Run は stdout に出す手順と同じ中身を Plan で返す (--json が出す)。dry-run は branch を作らない。
func TestRun_ReturnsPlan(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	skill := filepath.Join(repo, "SKILL.md")
	if err := os.WriteFile(skill, []byte("# skill\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// candidates は state なのでメモリ上に置く。skill と git の作業は OS で行う。
	fsys := statefsmem.New()
	candFile := "/state/candidates.jsonl"
	cand := candidates.Candidate{
		ID:              "dream-candidate-skill-body-x-001",
		Kind:            candidates.KindSkillBody,
		SkillPath:       skill,
		MemoryPath:      "/mem/x.md",
		AssociatedSkill: "x",
		Confidence:      "high",
		Diagnosis:       "memory の内容が skill に無い",
	}
	if err := candidates.Write(fsys, candFile, []candidates.Candidate{cand}); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	plan, err := Run(Opts{FS: fsys, CandidateID: cand.ID, CandidatesFile: candFile, Date: "2026-10-31", DryRun: true, Stdout: &stdout})
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(repo)
	if plan.CandidateID != cand.ID || plan.Kind != candidates.KindSkillBody || plan.Target != skill ||
		plan.RepoRoot != resolved || plan.Branch != "dream/2026-10-31-skill-body-x-001" || !plan.DryRun || plan.BranchCreated {
		t.Errorf("plan = %+v", plan)
	}
	if !strings.Contains(stdout.String(), plan.Branch) {
		t.Errorf("stdout に branch が無い: %q", stdout.String())
	}
	// 手順の最後に、commit の前に機械の点検を通す step がある。
	if !strings.Contains(stdout.String(), "agents-daemon dream check") {
		t.Errorf("stdout に dream check の step が無い: %q", stdout.String())
	}
}
