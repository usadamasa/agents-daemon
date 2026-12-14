// Package forget は dream Phase 3 Consolidate のうち、auto memory ファイルの削除を提供する。
//
// memory ディレクトリ (<Claude Code の設定ディレクトリ>/projects/<project>/memory) は Claude Code 組み込みの
// sandbox 保護により bash の rm では消せない。`agents-daemon dream forget` を sandbox.excludedCommands に
// 登録して呼ぶことで (agents-daemon:setup skill)、削除対象を「memory ディレクトリ直下の .md」に限定した
// うえで削除する。MEMORY.md の索引行も同時に除去して索引と実体の乖離を防ぐ。
package forget

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Opts は forget サブコマンドの実行パラメータ。
type Opts struct {
	FS        statefs.FS
	Names     []string // memory 名 (拡張子なし)
	MemoryDir string   // 空なら ClaudeDir/projects/<project>/memory
	Project   string   // 空なら Cwd から解決
	Cwd       string
	DryRun    bool

	ClaudeDir string // Claude Code の設定ディレクトリ (apppath.ClaudeConfigDir)
	Stdout    io.Writer
	Stderr    io.Writer
}

// Result は forget が消した (DryRun なら消すはずだった) memory のパス。stdout の行と同じものを持ち、`--json` は
// そのまま出す。
type Result struct {
	DryRun     bool     `json:"dry_run"`
	Paths      []string `json:"paths"`
	LinkedFrom []Link   `json:"linked_from"`
}

// Link は消す memory を [[name]] で指している箇所。
type Link struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Target string `json:"target"`
}

// Run は指定された memory を削除し、MEMORY.md の索引からも除去する。途中で削除に失敗したときは、そこまでに
// 消した分を Result に残す。
func Run(opts Opts) (Result, error) {
	if opts.Stdout == nil {
		opts.Stdout = io.Discard
	}
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	res := Result{DryRun: opts.DryRun, Paths: []string{}, LinkedFrom: []Link{}}
	if len(opts.Names) == 0 {
		return res, errors.New("削除する memory 名を 1 つ以上指定する")
	}
	fsys := opts.FS

	memDir, err := resolveMemoryDir(opts)
	if err != nil {
		return res, err
	}

	// 1 件でも解決できなければ何も消さない (部分適用で索引と実体が乖離するのを避ける)。
	// a と a.md (大文字小文字を区別しないファイルシステムでは a と A も) のように同じファイルへ解ける名前は
	// 1 つにまとめる。
	targets := make([]string, 0, len(opts.Names))
	bases := make([]string, 0, len(opts.Names))
	var seen []os.FileInfo
	for _, name := range opts.Names {
		path, base, err := resolveTarget(memDir, name)
		if err != nil {
			return res, err
		}
		info, err := fsys.Stat(path)
		if err != nil {
			return res, fmt.Errorf("memory %q が見つからない: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			return res, fmt.Errorf("memory %q (%s) は通常ファイルでない", name, path)
		}
		if slices.ContainsFunc(seen, func(s os.FileInfo) bool { return fsys.SameFile(s, info) }) {
			continue
		}
		seen = append(seen, info)
		targets = append(targets, path)
		bases = append(bases, base)
	}

	// 消した後に残るリンク切れを、消す前に見せる。直すかどうかは人が決めるので止めない。
	res.LinkedFrom, err = linksTo(fsys, memDir, targets)
	if err != nil {
		return res, err
	}
	for _, l := range res.LinkedFrom {
		_, _ = fmt.Fprintf(opts.Stdout, "%s:%d: [[%s]] が消す memory を指している\n", l.Path, l.Line, l.Target)
	}

	if opts.DryRun {
		for _, path := range targets {
			res.Paths = append(res.Paths, path)
			_, _ = fmt.Fprintf(opts.Stdout, "would remove %s\n", path)
		}
		return res, nil
	}

	for _, path := range targets {
		if err := fsys.Remove(path); err != nil {
			return res, fmt.Errorf("削除失敗 %s: %w", path, err)
		}
		res.Paths = append(res.Paths, path)
		_, _ = fmt.Fprintf(opts.Stdout, "removed %s\n", path)
	}
	return res, pruneIndex(fsys, filepath.Join(memDir, "MEMORY.md"), bases)
}

// linksTo は targets 以外の memory から、targets を [[name]] (frontmatter の name) で指す箇所を拾う。
func linksTo(fsys statefs.FS, memDir string, targets []string) ([]Link, error) {
	mems, err := corpus.LoadMemories(fsys, memDir)
	if err != nil {
		return nil, err
	}
	isTarget := make(map[string]bool, len(targets))
	for _, t := range targets {
		isTarget[t] = true
	}
	names := map[string]bool{}
	for _, m := range mems {
		if isTarget[m.Path] && m.Name != "" {
			names[m.Name] = true
		}
	}
	out := []Link{}
	for _, m := range mems {
		if isTarget[m.Path] {
			continue
		}
		links, err := corpus.WikiLinks(fsys, m.Path)
		if err != nil {
			return nil, err
		}
		for _, l := range links {
			if names[l.Target] {
				out = append(out, Link{Path: m.Path, Line: l.Line, Target: l.Target})
			}
		}
	}
	return out, nil
}

// resolveMemoryDir は削除対象の memory ディレクトリを決める。
func resolveMemoryDir(opts Opts) (string, error) {
	if opts.MemoryDir != "" {
		return opts.MemoryDir, nil
	}
	project, err := dream.ResolveProject(opts.Project, opts.Cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(opts.ClaudeDir, "projects", project, "memory"), nil
}

// resolveTarget は memory 名を実ファイルパスへ解決する。
// memory ディレクトリ直下から外れる入力は拒否する。
func resolveTarget(memDir, name string) (path, base string, err error) {
	base = strings.TrimSuffix(name, ".md")
	if base == "" {
		return "", "", fmt.Errorf("memory 名 %q が空", name)
	}
	// 大文字小文字を区別しないファイルシステムでは memory.md も索引を指すので、大小を無視して拒む。
	if strings.EqualFold(base, "MEMORY") {
		return "", "", errors.New("MEMORY.md は索引なので削除できない")
	}
	path = filepath.Join(memDir, base+".md")
	if filepath.Dir(path) != filepath.Clean(memDir) {
		return "", "", fmt.Errorf("memory 名 %q は memory ディレクトリの外を指す", name)
	}
	return path, base, nil
}

// pruneIndex は MEMORY.md から削除済み memory を指すリンクを除去する。行のリンクが全部消えるならその行ごと除き、
// 残る memory を指すリンクがある行はそのリンクを残す。
// MEMORY.md が無い memory ディレクトリもあるため、不在は正常扱い。
// Claude Code が書き直しの途中を読まないよう、一時ファイルからの rename で置き換え、権限は元のものに戻す。
func pruneIndex(fsys statefs.FS, indexPath string, bases []string) error {
	info, err := fsys.Stat(indexPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("MEMORY.md 読み込み失敗: %w", err)
	}
	raw, err := afero.ReadFile(fsys, indexPath)
	if err != nil {
		return fmt.Errorf("MEMORY.md 読み込み失敗: %w", err)
	}

	removed := make(map[string]bool, len(bases))
	needles := make([]string, 0, len(bases))
	for _, base := range bases {
		removed[base+".md"] = true
		needles = append(needles, "]("+base+".md)")
	}

	lines := strings.Split(string(raw), "\n")
	kept := make([]string, 0, len(lines))
	changed := false
	for _, line := range lines {
		if !slices.ContainsFunc(needles, func(n string) bool { return strings.Contains(line, n) }) {
			kept = append(kept, line)
			continue
		}
		pruned, drop := pruneLine(line, removed)
		if drop || pruned != line {
			changed = true
		}
		if !drop {
			kept = append(kept, pruned)
		}
	}
	if !changed {
		return nil
	}
	if err := statefile.WriteFileAtomic(fsys, indexPath, ".MEMORY.md.*.tmp", []byte(strings.Join(kept, "\n"))); err != nil {
		return fmt.Errorf("MEMORY.md 書き込み失敗: %w", err)
	}
	return fsys.Chmod(indexPath, info.Mode().Perm())
}

// indexLinkRe は索引の行の Markdown のリンク 1 つと、その後ろに続く区切り (` / ` や `, `) を拾う。
var indexLinkRe = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]*)\)(\s*[/,|、・]\s*)?`)

// pruneLine は line から removed を指すリンクを除いた行を返す。行に残る memory (同じディレクトリの .md) へのリンクが
// 無くなるなら drop を真にする。URL のような memory でないリンクは、行を残す理由に数えない。
func pruneLine(line string, removed map[string]bool) (pruned string, drop bool) {
	matches := indexLinkRe.FindAllStringSubmatchIndex(line, -1)
	hit, rest := 0, 0
	for _, m := range matches {
		target := line[m[2]:m[3]]
		switch {
		case removed[target]:
			hit++
		case strings.HasSuffix(target, ".md") && !strings.ContainsAny(target, "/:"):
			rest++
		}
	}
	if hit == 0 {
		return line, false
	}
	if rest == 0 {
		return "", true
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		if !removed[line[m[2]:m[3]]] {
			continue
		}
		b.WriteString(line[last:m[0]])
		last = m[1]
	}
	b.WriteString(line[last:])
	// 行末のリンクを除いたときに残る前の区切りを落とす。
	return strings.TrimRight(b.String(), " /,|、・"), false
}
