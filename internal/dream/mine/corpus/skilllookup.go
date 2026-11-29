package corpus

import (
	"fmt"
	"strings"
)

// LoadSkillFromDirs は複数の候補ディレクトリを順に試して skill をロードする。
// 見つかった時点で終了。すべて見つからなければエラー。
//
// 用途: global skills (Claude Code の設定ディレクトリの skills と規約の skillDirs) と
// project-local skills (<project_root>/.claude/skills) の両方を探索する。
//
// name は harvest の記録から来るので、置き場の直下の 1 要素にならない名前 (区切りを含む、. か ..) は拒む。
func LoadSkillFromDirs(dirs []string, name string) (Skill, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return Skill{}, fmt.Errorf("skill 名 %q は skill の置き場の直下を指さない", name)
	}
	var lastErr error
	for _, d := range dirs {
		if d == "" {
			continue
		}
		sk, err := loadSkill(d, name)
		if err == nil {
			return sk, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no skill dirs provided")
	}
	return Skill{}, fmt.Errorf("skill %q not found in any dir: %w", name, lastErr)
}
