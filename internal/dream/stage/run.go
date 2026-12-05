// Package stage は dream 7-phase pipeline の Phase 6 Stage を提供する。
//
// mine が出力した candidates.jsonl を読み、user 承認 gate 用の Markdown レポートを
// cwd の tmp/dream/YYYY-MM-DD-<slug>.md として生成する。
// LLM 呼び出しなし。proposed_change の diff 本文は Adopt phase で埋める。
package stage

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Opts は stage サブコマンドの実行パラメータ。
type Opts struct {
	FS             statefs.FS // candidates を読み、レポートを書く FS
	Project        string     // 必須 (canonical name か絶対パス)
	Date           string     // 空なら今日
	CandidatesFile string     // 空なら StateDir/candidates/<slug>-<date>.jsonl
	OutFile        string     // 空なら Cwd/tmp/dream/<date>-<slug>.md
	StateDir       string     // dream の state ディレクトリ (dream.Dir)。CandidatesFile 未指定時に必要
	Verbose        bool

	Cwd    string // os.Getwd 相当 (呼び出し側で解決)。OutFile 未指定時に必要
	Stderr io.Writer
}

// Summary は stage 1 回分の処理の数。--verbose はこれを 1 行で stderr に出し、`--json` はそのまま stdout に出す。
type Summary struct {
	Project    string `json:"project"`
	Candidates int    `json:"candidates"`
	Report     string `json:"report"`
}

// Run は stage phase 一回分を実行する。
func Run(opts Opts) (Summary, error) {
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	if opts.Project == "" {
		return Summary{}, errors.New("--project は必須 (canonical name か絶対パスを指定)")
	}
	project, err := dream.ResolveProject(opts.Project, "")
	if err != nil {
		return Summary{}, err
	}
	opts.Project = project

	resolvedDate, err := dream.ResolveDate(opts.Date)
	if err != nil {
		return Summary{}, err
	}
	resolvedCandidates := opts.CandidatesFile
	if resolvedCandidates == "" {
		if opts.StateDir == "" {
			return Summary{}, errors.New("StateDir が未解決 (呼び出し側が apppath で決める)")
		}
		resolvedCandidates = candidates.Path(opts.StateDir, opts.Project, resolvedDate)
	}
	outFile := opts.OutFile
	if outFile == "" {
		if opts.Cwd == "" {
			return Summary{}, errors.New("--out 未指定かつ cwd も不明")
		}
		outFile = reportPath(opts.Cwd, opts.Project, resolvedDate)
	}

	cands, err := candidates.Read(opts.FS, resolvedCandidates)
	if err != nil {
		return Summary{}, fmt.Errorf("candidates 読み込み失敗 (%s): %w", resolvedCandidates, err)
	}

	report := renderReport(opts.Project, resolvedDate, cands)
	if err := opts.FS.MkdirAll(filepath.Dir(outFile), 0o750); err != nil {
		return Summary{}, fmt.Errorf("出力ディレクトリ作成失敗: %w", err)
	}
	if err := afero.WriteFile(opts.FS, outFile, []byte(report), 0o600); err != nil {
		return Summary{}, fmt.Errorf("レポート書き込み失敗: %w", err)
	}

	sum := Summary{Project: opts.Project, Candidates: len(cands), Report: outFile}
	if opts.Verbose {
		_, _ = fmt.Fprintf(opts.Stderr, "project=%s candidates=%d report=%s\n", sum.Project, sum.Candidates, sum.Report)
	}
	return sum, nil
}
