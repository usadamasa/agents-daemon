// Package harvest は dream 7-phase pipeline の Phase 1 Harvest を提供する。
//
// Claude Code の session JSONL を走査し、PII を除去して state ディレクトリ配下に
// 1 行 1 セッションの harvest jsonl として集約する。
//
// cwd 非依存で動作する (Stop hook から任意 project 下で呼ばれるため)。
package harvest

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/policy"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Opts は harvest サブコマンドの実行パラメータ。値は呼び出し側 (cobra) で解決済み。
type Opts struct {
	// FS は dream の state (harvest-state.json、harvest の記録、掃除) を読み書きする FS。
	// セッションの transcript (ProjectsDir) は OS から読む。
	FS          statefs.FS
	ProjectsDir string // 空なら ClaudeDir/projects
	StateDir    string // dream の state ディレクトリ (dream.Dir)。必須
	Days        int    // 走査する直近日数 (mtime ベース)
	ProjectGlob string // canonical name substring 一致
	Incremental bool   // 前回 harvest 以降のみ
	Verbose     bool   // 処理サマリを Stderr へ
	ClaudeDir   string // Claude Code の設定ディレクトリ (apppath.ClaudeConfigDir)
	// PII は規約のファイルから受けた伏せ字化の規則。組み込みの規則 (email、電話番号) に足して当てる。
	PII    []policy.PIIRule
	Stderr io.Writer
}

// Summary は harvest 1 回分の処理の数。--verbose はこれを 1 行で stderr に出し、`--json` はそのまま stdout に出す。
type Summary struct {
	Harvested        int    `json:"harvested"`
	Written          int    `json:"written"`
	SkippedDuplicate int    `json:"skipped_duplicate"`
	Pruned           int    `json:"pruned"`
	Out              string `json:"out"`
}

// Run は harvest phase 一回分を実行する。呼び出し側は cobra Command から Opts を組み立てて呼ぶ。
//
// 書き込みの前に state ディレクトリの保持期間を過ぎたファイルを消す。daemon の housekeeping は
// rex の外では走らないので、Stop のたびに起きるこのコマンドが書き手として掃除する。
func Run(opts Opts) (Summary, error) {
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	if opts.StateDir == "" {
		return Summary{}, errors.New("StateDir が未解決 (呼び出し側が apppath で決める)")
	}

	// 規則が組めないまま走査すると伏せずに書き出すので、state に触る前に止める。
	m, err := newMasker(opts.PII)
	if err != nil {
		return Summary{}, err
	}

	resolvedProjects := opts.ProjectsDir
	if resolvedProjects == "" {
		resolvedProjects = filepath.Join(opts.ClaudeDir, "projects")
	}

	state, err := loadState(opts.FS, opts.StateDir)
	if err != nil {
		return Summary{}, fmt.Errorf("state 読み込み失敗: %w", err)
	}

	runStart := time.Now()
	pruned, err := dream.Prune(opts.FS, opts.StateDir, runStart)
	if err != nil {
		return Summary{}, fmt.Errorf("state の掃除失敗: %w", err)
	}

	filter := &walkFilter{
		projectGlob: opts.ProjectGlob,
		incremental: opts.Incremental,
		lastRun:     state.LastRunTS,
	}

	var records []record.Record
	scanFailed := false
	err = walkJSONLFiles(resolvedProjects, walkOptions{Days: opts.Days}, func(path string) error {
		if !filter.accept(path, resolvedProjects) {
			return nil
		}
		rec, err := scanSessionFile(path, m)
		if err != nil {
			scanFailed = true
			return nil
		}
		if rec == nil {
			return nil
		}
		records = append(records, *rec)
		return nil
	})
	if err != nil {
		return Summary{}, fmt.Errorf("スキャン失敗: %w", err)
	}

	writeStats, err := record.Write(opts.FS, opts.StateDir, records)
	if err != nil {
		return Summary{}, fmt.Errorf("書き込み失敗: %w", err)
	}

	// 読めなかったセッションがあれば LastRunTS を進めない。次の --incremental がそのセッションを読み直せるようにする。
	if !scanFailed {
		state.LastRunTS = runStart.Format(time.RFC3339)
	}
	if err := saveState(opts.FS, opts.StateDir, state); err != nil {
		return Summary{}, fmt.Errorf("state 保存失敗: %w", err)
	}

	sum := Summary{
		Harvested: len(records), Written: writeStats.Written, SkippedDuplicate: writeStats.SkippedDuplicate,
		Pruned: pruned, Out: filepath.Join(opts.StateDir, "harvest"),
	}
	if opts.Verbose {
		_, _ = fmt.Fprintf(opts.Stderr, "harvested=%d written=%d skipped=%d pruned=%d out=%s\n",
			sum.Harvested, sum.Written, sum.SkippedDuplicate, sum.Pruned, sum.Out)
	}
	return sum, nil
}
