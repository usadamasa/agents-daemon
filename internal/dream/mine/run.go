// Package mine は dream 7-phase pipeline の Phase 2 Mine を提供する。
//
// harvest の出力と対象 project の feedback memory・skill 本体を
// 突き合わせて、skill 本体反映の migration 候補と重複 memory 削除候補を
// candidates.jsonl として抽出する。
package mine

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Stderr は cobra 側で必ず inject されるが、テストや直呼び用に nil 時は Discard に fallback する。

// Opts は mine サブコマンドの実行パラメータ。
type Opts struct {
	// FS は harvest と memory を読み、candidates を書く FS。skill は置き場の symlink をたどるので OS から読む。
	FS         statefs.FS
	Project    string // "" なら Cwd から canonicalize
	StateDir   string // dream の state ディレクトリ (dream.Dir)。必須
	HarvestDir string // 空なら StateDir/harvest
	MemoryDir  string // 空なら ClaudeDir/projects/<project>/memory
	SkillsDir  string // 空なら ClaudeDir/skills
	Date       string // 空なら今日
	Verbose    bool

	// ExtraSkillDirs は規約の skillDirs。SkillsDir の後、project の .claude/skills の前に走査する。
	ExtraSkillDirs []string
	// SkillNamePrefixes は規約の skillNamePrefixes。skill 名から外して memory 名と照合する。
	SkillNamePrefixes []string

	ClaudeDir string // Claude Code の設定ディレクトリ (apppath.ClaudeConfigDir)
	Cwd       string
	Stderr    io.Writer
}

// Summary は mine 1 回分の処理の数。--verbose はこれを 1 行で stderr に出し、`--json` はそのまま stdout に出す。
type Summary struct {
	Project     string `json:"project"`
	Sessions    int    `json:"sessions"`
	Skills      int    `json:"skills"`
	Memories    int    `json:"memories"`
	Candidates  int    `json:"candidates"`
	SkillBody   int    `json:"skill_body"`
	MemoryDedup int    `json:"memory_dedup"`
	Unhomed     int    `json:"unhomed"`
	Out         string `json:"out"`
}

// Run は mine phase 一回分を実行する。
func Run(opts Opts) (Summary, error) {
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	if opts.StateDir == "" {
		return Summary{}, errors.New("StateDir が未解決 (呼び出し側が apppath で決める)")
	}

	project, err := dream.ResolveProject(opts.Project, opts.Cwd)
	if err != nil {
		return Summary{}, fmt.Errorf("project 解決失敗: %w", err)
	}

	resolvedHarvest := opts.HarvestDir
	if resolvedHarvest == "" {
		resolvedHarvest = filepath.Join(opts.StateDir, "harvest")
	}
	resolvedMemory := opts.MemoryDir
	if resolvedMemory == "" {
		resolvedMemory = filepath.Join(opts.ClaudeDir, "projects", project, "memory")
	}
	resolvedSkills := opts.SkillsDir
	if resolvedSkills == "" {
		resolvedSkills = filepath.Join(opts.ClaudeDir, "skills")
	}
	resolvedDate, err := dream.ResolveDate(opts.Date)
	if err != nil {
		return Summary{}, err
	}

	// 1. harvest: 対象 project のセッション
	sessions, err := record.LoadForProject(opts.FS, resolvedHarvest, project)
	if err != nil {
		return Summary{}, fmt.Errorf("harvest 読み込み失敗: %w", err)
	}

	// 2. 対象 skill セット: セッションで invoked された skill をベースに
	invokedSkills := extractInvokedSkills(sessions)

	// 3. 各 skill の実体を読み込む。
	// 探索順: global → 規約の置き場 → project-local (project 固有 skill を拾う)
	skillDirs := append([]string{resolvedSkills}, opts.ExtraSkillDirs...)
	if projRoot := projectRootFromSessions(sessions); projRoot != "" {
		skillDirs = append(skillDirs, filepath.Join(projRoot, ".claude", "skills"))
	}
	skills := make(map[string]corpus.Skill)
	for _, name := range invokedSkills {
		s, err := corpus.LoadSkillFromDirs(skillDirs, name)
		if err != nil {
			// plugin 由来 (e.g., commit-commands:commit-push-pr) や外部 skill は skip
			continue
		}
		skills[name] = s
	}

	// 4. memory: 対象 project の feedback memory
	mems, err := corpus.LoadMemories(opts.FS, resolvedMemory)
	if err != nil {
		return Summary{}, fmt.Errorf("memory 読み込み失敗: %w", err)
	}

	// 5. candidate 生成
	cands := generateCandidates(mems, skills, project, sessions, opts.SkillNamePrefixes)

	// 6. jsonl 出力
	outFile := candidates.Path(opts.StateDir, project, resolvedDate)
	if err := candidates.Write(opts.FS, outFile, cands); err != nil {
		return Summary{}, fmt.Errorf("candidates 書き込み失敗: %w", err)
	}

	sum := Summary{Project: project, Sessions: len(sessions), Skills: len(skills), Memories: len(mems), Candidates: len(cands), Out: outFile}
	sum.SkillBody, sum.MemoryDedup, sum.Unhomed = candidates.CountByKind(cands)
	if opts.Verbose {
		_, _ = fmt.Fprintf(opts.Stderr,
			"project=%s sessions=%d skills=%d memories=%d candidates=%d (skill_body=%d memory_dedup=%d unhomed=%d) out=%s\n",
			sum.Project, sum.Sessions, sum.Skills, sum.Memories, sum.Candidates, sum.SkillBody, sum.MemoryDedup, sum.Unhomed, sum.Out)
	}
	return sum, nil
}
