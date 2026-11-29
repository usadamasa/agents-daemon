// Package candidates は dream 7-phase pipeline の Mine 出力 (candidates.jsonl) の書式と読み書きを持つ。
// 書き手の mine の下に置き、読み手の stage / adopt もこのパッケージを使う。
//
// candidates.jsonl は 1 行 1 レコードで、各行は Candidate の JSON エンコード。
package candidates

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Candidate.Kind の値。mine が分類し、stage / adopt が分岐に使う。
const (
	KindSkillBody   = "skill_body"   // memory 内容を skill 本体へ反映する候補
	KindMemoryDedup = "memory_dedup" // skill 本体に反映済みで memory を削除する候補
	KindUnhomed     = "unhomed"      // association 先 skill が無く行き先未定の候補
)

// Candidate.Confidence の値。KindUnhomed は coverage 判定を持たないため ConfidenceUnknown になる。
const (
	ConfidenceHigh    = "high"
	ConfidenceMedium  = "medium"
	ConfidenceLow     = "low"
	ConfidenceUnknown = "unknown"
)

// Candidate は Mine 出力 1 件を表す。mine/stage/adopt の 3 サブコマンドで共有する。
//
// SkillPath のみ omitempty (memory_dedup 候補では skill 実体が無い場合があるため)。
type Candidate struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`             // Kind* 定数のいずれか
	AssociatedSkill  string   `json:"associated_skill"` // 関連 skill 名 (Mine が推定。KindUnhomed では空)
	MemoryPath       string   `json:"memory_path"`      // 対象 memory 実体パス
	SkillPath        string   `json:"skill_path,omitempty"`
	ScopedToProject  string   `json:"scoped_to_project"`
	Diagnosis        string   `json:"diagnosis"`
	EvidenceSessions []string `json:"evidence_sessions"`
	Confidence       string   `json:"confidence"` // Confidence* 定数のいずれか
	CoverageRatio    float64  `json:"coverage_ratio"`
}

// filename は Mine 出力 / Stage 入力 / Adopt 入力で共通の
// "<project-slug>-YYYY-MM-DD.jsonl" 形式ファイル名を返す。
//
// project canonical name の先頭 - を除去した残りを stub として使う。
// 例: project="-Users-x-workspace", date="2026-07-20"
//
//	→ "Users-x-workspace-2026-07-20.jsonl"
//
// project と date は呼び手の入口 (dream.ResolveProject、dream.ResolveDate) で検証済みの前提。それでもパスの区切りは
// - に置き換え、名前が candidates の直下の 1 要素から外れないようにする。
func filename(project, date string) string {
	stub := strings.TrimPrefix(project, "-")
	return strings.NewReplacer("/", "-", `\`, "-").Replace(fmt.Sprintf("%s-%s.jsonl", stub, date))
}

// Path は state ディレクトリ / project / date から candidates.jsonl の絶対パスを組み立てる。
// mine が書き stage/adopt が読む共通のパス規約。
func Path(stateDir, project, date string) string {
	return filepath.Join(stateDir, "candidates", filename(project, date))
}
