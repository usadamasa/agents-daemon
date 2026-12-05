package mine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// dailyPrefix は規約から渡る接頭辞の例。memory 名の "standup" を skill "daily-standup" へ結ぶ。
var dailyPrefix = []string{"daily"}

func TestGenerateCandidates_PIIMigration(t *testing.T) {
	// coverage 0% ケース: PII rule が skill body に一切ない → skill_body high
	mems := []corpus.Memory{
		{
			Name:        "feedback-standup-no-pii",
			Description: "PII を伏せる",
			Type:        "feedback",
			Body:        "**How to apply:** standup では面接候補者名を一次面接に一般化する｡",
			Path:        "/mem/feedback_standup_no_pii.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "SKILL body without PII rule"},
	}
	cands := generateCandidates(mems, skills, "-Users-x-workspace", []record.Record{}, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(cands))
	}
	c := cands[0]
	if c.Kind != "skill_body" || c.Confidence != "high" {
		t.Errorf("Kind=%q Confidence=%q", c.Kind, c.Confidence)
	}
	// target 相当情報は AssociatedSkill + MemoryPath + SkillPath の 3 つ｡
	// Adopt phase が SkillPath (SKILL.md) を Edit 対象として使う｡
	if c.AssociatedSkill != "daily-standup" {
		t.Errorf("AssociatedSkill = %q; want daily-standup", c.AssociatedSkill)
	}
	if c.ScopedToProject != "-Users-x-workspace" {
		t.Errorf("ScopedToProject = %q", c.ScopedToProject)
	}
	if c.MemoryPath != "/mem/feedback_standup_no_pii.md" {
		t.Errorf("MemoryPath = %q", c.MemoryPath)
	}
}

func TestGenerateCandidates_FullyCoveredMemoryDedup(t *testing.T) {
	// coverage 100% ケース: memory 内容が skill body に完全 inline → memory_dedup high
	mems := []corpus.Memory{
		{
			Name:        "feedback-standup-date-range",
			Description: "date range default",
			Type:        "feedback",
			Body:        "Done は前営業日 / Doing は当日",
			Path:        "/mem/feedback_standup_date_range.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "日付モデル: Done は前営業日 / Doing は当日"},
	}
	cands := generateCandidates(mems, skills, "-Users-x-workspace", nil, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(cands))
	}
	c := cands[0]
	if c.Kind != "memory_dedup" || c.Confidence != "high" {
		t.Errorf("Kind=%q Confidence=%q", c.Kind, c.Confidence)
	}
}

func TestGenerateCandidates_UnhomedWhenNoAssociatedSkill(t *testing.T) {
	// association 先が無い memory も候補として出す｡skip すると stage レポートに現れず、
	// 行き先を決める機会が消える｡
	mems := []corpus.Memory{
		{
			Name:        "feedback-random",
			Description: "unrelated to any skill",
			Type:        "feedback",
			Body:        "何かのフィードバック",
			Path:        "/mem/x.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "some body"},
	}
	cands := generateCandidates(mems, skills, "-p", nil, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("expected 1 unhomed candidate, got %d: %+v", len(cands), cands)
	}
	c := cands[0]
	if c.Kind != "unhomed" {
		t.Errorf("Kind = %q; want unhomed", c.Kind)
	}
	if c.AssociatedSkill != "" {
		t.Errorf("AssociatedSkill = %q; want empty", c.AssociatedSkill)
	}
	if c.MemoryPath != "/mem/x.md" {
		t.Errorf("MemoryPath = %q", c.MemoryPath)
	}
	if !strings.Contains(c.Diagnosis, "feedback-random") {
		t.Errorf("Diagnosis に memory 名が入っていない: %q", c.Diagnosis)
	}
	if c.ID == "" || strings.Contains(c.ID, "--") {
		t.Errorf("ID = %q", c.ID)
	}
}

func TestGenerateCandidates_UnhomedIDsAreUniquePerMemory(t *testing.T) {
	mems := []corpus.Memory{
		{Name: "feedback-alpha", Type: "feedback", Body: "a", Path: "/mem/a.md"},
		{Name: "feedback-beta", Type: "feedback", Body: "b", Path: "/mem/b.md"},
	}
	cands := generateCandidates(mems, map[string]corpus.Skill{}, "-p", nil, nil)
	if len(cands) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(cands))
	}
	if cands[0].ID == cands[1].ID {
		t.Errorf("ID が重複している: %q", cands[0].ID)
	}
}

func TestGenerateCandidates_IncludesEvidenceSessions(t *testing.T) {
	mems := []corpus.Memory{
		{
			Name: "feedback-standup-default-channel",
			Type: "feedback",
			Body: "デフォルトは #team-standup に投稿",
			Path: "/mem/a.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "no channel default here"},
	}
	sessions := []record.Record{
		{SessionID: "sess-a", SkillsInvoked: []string{"daily-standup"}, CWDProject: "-p"},
		{SessionID: "sess-b", SkillsInvoked: []string{"team-obsidian"}, CWDProject: "-p"},
		{SessionID: "sess-c", SkillsInvoked: []string{"daily-standup", "weekly-report"}, CWDProject: "-p"},
	}
	cands := generateCandidates(mems, skills, "-p", sessions, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("candidates: %d", len(cands))
	}
	got := cands[0].EvidenceSessions
	// daily-standup を invoke したセッションだけ入る (sess-a, sess-c)
	if len(got) != 2 {
		t.Errorf("expected 2 evidence sessions (sess-a, sess-c), got %v", got)
	}
}

func TestGenerateCandidates_SingleEvidenceSessionIsLowConfidence(t *testing.T) {
	// coverage 0% (単独なら skill_body high) でも、根拠が 1 セッションだけなら low に落とす｡
	mems := []corpus.Memory{
		{
			Name: "feedback-standup-no-pii",
			Type: "feedback",
			Body: "**How to apply:** standup では面接候補者名を一次面接に一般化する｡",
			Path: "/mem/a.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "SKILL body without PII rule"},
	}
	sessions := []record.Record{
		{SessionID: "sess-a", SkillsInvoked: []string{"daily-standup"}, CWDProject: "-p"},
		{SessionID: "sess-b", SkillsInvoked: []string{"team-obsidian"}, CWDProject: "-p"},
	}
	cands := generateCandidates(mems, skills, "-p", sessions, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("candidates: %d", len(cands))
	}
	c := cands[0]
	if len(c.EvidenceSessions) != 1 {
		t.Fatalf("EvidenceSessions = %v; want 1 session", c.EvidenceSessions)
	}
	if c.Kind != "skill_body" || c.Confidence != "low" {
		t.Errorf("Kind=%q Confidence=%q; want skill_body low", c.Kind, c.Confidence)
	}
}

func TestGenerateCandidates_MultipleEvidenceSessionsKeepCoverageConfidence(t *testing.T) {
	mems := []corpus.Memory{
		{
			Name: "feedback-standup-no-pii",
			Type: "feedback",
			Body: "**How to apply:** standup では面接候補者名を一次面接に一般化する｡",
			Path: "/mem/a.md",
		},
	}
	skills := map[string]corpus.Skill{
		"daily-standup": {Name: "daily-standup", Body: "SKILL body without PII rule"},
	}
	sessions := []record.Record{
		{SessionID: "sess-a", SkillsInvoked: []string{"daily-standup"}, CWDProject: "-p"},
		{SessionID: "sess-b", SkillsInvoked: []string{"daily-standup"}, CWDProject: "-p"},
	}
	cands := generateCandidates(mems, skills, "-p", sessions, dailyPrefix)
	if len(cands) != 1 {
		t.Fatalf("candidates: %d", len(cands))
	}
	if c := cands[0]; c.Confidence != "high" {
		t.Errorf("Confidence=%q; want high", c.Confidence)
	}
}

func TestCandidatesWrite_JsonlFormat(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "candidates.jsonl")
	cands := []candidates.Candidate{
		{
			ID:               "dream-candidate-daily-standup-001",
			Kind:             "skill_body",
			AssociatedSkill:  "daily-standup",
			MemoryPath:       "/mem/a.md",
			ScopedToProject:  "-Users-x-workspace",
			Diagnosis:        "PII rule not inlined",
			EvidenceSessions: []string{"sess1", "sess2"},
			Confidence:       "high",
			CoverageRatio:    0.0,
		},
	}
	if err := candidates.Write(statefs.OS(), outFile, cands); err != nil {
		t.Fatalf("candidates.Write: %v", err)
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}
	var got candidates.Candidate
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.ID != cands[0].ID {
		t.Errorf("ID = %q", got.ID)
	}
	if got.Kind != "skill_body" {
		t.Errorf("Kind = %q", got.Kind)
	}
	if len(got.EvidenceSessions) != 2 {
		t.Errorf("EvidenceSessions = %v", got.EvidenceSessions)
	}
}

func TestBuildCandidateID_Deterministic(t *testing.T) {
	id1 := buildCandidateID("daily-standup", corpus.Memory{Path: "/mem/feedback_notes.md", Name: "feedback-notes"})
	if id1 != "dream-candidate-daily-standup-feedback_notes" {
		t.Errorf("id1 = %q", id1)
	}
	id2 := buildCandidateID("unhomed", corpus.Memory{Path: "/mem/random.md"})
	if id2 != "dream-candidate-unhomed-random" {
		t.Errorf("id2 = %q", id2)
	}
}
