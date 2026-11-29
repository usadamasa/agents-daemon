package mine

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
)

// generateCandidates は memory / skill / harvest を突き合わせて candidates を生成する。
// 出力は candidates.Candidate (mine/stage/adopt で共有される canonical schema)。
// prefixes は skill 名から外して memory 名と照合する接頭辞 (規約の skillNamePrefixes)。
func generateCandidates(mems []corpus.Memory, skills map[string]corpus.Skill, project string, sessions []record.Record, prefixes []string) []candidates.Candidate {
	// skill 名リスト (findAssociatedSkill 用)
	skillNames := make([]string, 0, len(skills))
	for n := range skills {
		skillNames = append(skillNames, n)
	}
	sort.Strings(skillNames)

	// skill 名 → その skill を invoke した session_id リスト
	sessionsBySkill := make(map[string][]string)
	for _, s := range sessions {
		for _, sk := range s.SkillsInvoked {
			sessionsBySkill[sk] = append(sessionsBySkill[sk], s.SessionID)
		}
	}

	var out []candidates.Candidate
	for _, m := range mems {
		skillName := findAssociatedSkill(m.Name, m.Description, skillNames, prefixes)
		if skillName == "" {
			// association 先が無い memory も 1 行出す。skip すると行き先を決める機会が
			// stage レポートに現れないまま memory が残り続ける。
			out = append(out, candidates.Candidate{
				ID:              buildCandidateID("unhomed", m),
				Kind:            candidates.KindUnhomed,
				MemoryPath:      m.Path,
				ScopedToProject: project,
				Diagnosis:       buildUnhomedDiagnosis(m),
				Confidence:      candidates.ConfidenceUnknown,
			})
			continue
		}
		loaded, ok := skills[skillName]
		if !ok {
			continue
		}

		phrases := extractApplicabilityPhrases(m.Body)
		cov := computeCoverage(phrases, loaded.Body)
		cls := classifyCoverage(cov)

		// 1 セッションだけの根拠は noise と区別できないので、coverage の判定によらず low に落とす。
		evidence := sessionsBySkill[skillName]
		if len(evidence) == 1 {
			cls.Confidence = candidates.ConfidenceLow
		}

		cand := candidates.Candidate{
			ID:               buildCandidateID(skillName, m),
			Kind:             cls.Kind,
			AssociatedSkill:  skillName,
			MemoryPath:       m.Path,
			SkillPath:        filepath.Join(loaded.RealPath, "SKILL.md"),
			ScopedToProject:  project,
			Diagnosis:        buildDiagnosis(cls, m, cov),
			EvidenceSessions: evidence,
			Confidence:       cls.Confidence,
			CoverageRatio:    cov.ratio(),
		}
		out = append(out, cand)
	}
	return out
}

// buildCandidateID は "dream-candidate-<skill>-<memory>" 形式で ID を生成する。<memory> は memory のファイル名から
// .md を除いたもの (memory ディレクトリの中で一意)。ほかの memory の増減で ID が変わらないよう、memory 自体から決める。
// 行き先の無い memory は <skill> を unhomed にする。
func buildCandidateID(skillName string, m corpus.Memory) string {
	return fmt.Sprintf("dream-candidate-%s-%s", skillName, strings.TrimSuffix(filepath.Base(m.Path), ".md"))
}

// buildDiagnosis は human-readable な診断メモを組み立てる。
func buildDiagnosis(cls classification, m corpus.Memory, cov coverage) string {
	pct := int(cov.ratio() * 100)
	switch cls.Kind {
	case candidates.KindSkillBody:
		return fmt.Sprintf("memory %q の %d/%d フレーズ (%d%%) しか skill 本体に反映されていない - migration 候補",
			m.Name, cov.Covered, cov.Total, pct)
	case candidates.KindMemoryDedup:
		return fmt.Sprintf("memory %q は skill 本体に %d%% 反映済み - memory 側の削除候補",
			m.Name, pct)
	}
	return ""
}

// buildUnhomedDiagnosis は association 先 skill が無い memory 向けの診断メモを組み立てる。
func buildUnhomedDiagnosis(m corpus.Memory) string {
	return fmt.Sprintf("memory %q に domain overlap する skill が見つからない - 行き先未定。"+
		"dream skill の行き先テーブルで行き先を決める", m.Name)
}
