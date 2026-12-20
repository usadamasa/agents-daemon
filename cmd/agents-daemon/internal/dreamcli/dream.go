// Package dreamcli は `agents-daemon dream` の組み立て (flag と、環境を dream パッケージの各 phase へ渡す配線) を持つ。
package dreamcli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/jsonflag"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/dream/adopt"
	"github.com/usadamasa/agents-daemon/internal/dream/check"
	"github.com/usadamasa/agents-daemon/internal/dream/forget"
	"github.com/usadamasa/agents-daemon/internal/dream/harvest"
	"github.com/usadamasa/agents-daemon/internal/dream/mine"
	"github.com/usadamasa/agents-daemon/internal/dream/policy"
	"github.com/usadamasa/agents-daemon/internal/dream/stage"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Commands は root に登録するコマンド。
func Commands() []*cobra.Command {
	return []*cobra.Command{newDreamCmd()}
}

// newDreamCmd は `agents-daemon dream` を組み立てる。
//
// dream は Claude Code の記憶階層 (CLAUDE.md / auto memory / skill) の consolidation で、
// 手順は `agents-daemon:dream` skill が持つ。ここにあるのはその実行系 5 phase と、利用者の規約を出す policy。
// state は dream.Dir(apppath の StateDir) に置き、各 phase は解決済みの絶対パスを受け取る。
func newDreamCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dream",
		Short: "記憶階層 (CLAUDE.md / auto memory / skill) の consolidation を支える 5 phase",
		Long: "Claude Code の記憶階層と skill 群を Harvest → Mine → Stage → Adopt の順に再編するための\n" +
			"サブコマンド群。forget は Consolidate で役目を終えた auto memory を消す。\n" +
			"check は adopt の後の機械の点検で、error の項目があれば exit code 1 で終わる。\n" +
			"いつ・何のために回すかは agents-daemon:dream skill が持つ。\n" +
			"--json は各 phase の結果 (harvest・mine・stage は --verbose と同じサマリ、adopt は手順の中身、\n" +
			"forget は消したパスとリンク元、check は点検の項目) を stdout に出す。policy は利用者の規約 (config.json の dream.policy) を JSON で出す。\n" +
			"state は ${XDG_STATE_HOME:-~/.local/state}/agents-daemon/dream/ に置く。",
	}
	cmd.AddCommand(newDreamHarvestCmd())
	cmd.AddCommand(newDreamMineCmd())
	cmd.AddCommand(newDreamStageCmd())
	cmd.AddCommand(newDreamAdoptCmd())
	cmd.AddCommand(newDreamForgetCmd())
	cmd.AddCommand(newDreamCheckCmd())
	cmd.AddCommand(newDreamPolicyCmd())
	return cmd
}

func newDreamCheckCmd() *cobra.Command {
	var opts check.Opts
	var skillsDir, pluginsFile string
	cmd := &cobra.Command{
		Use:   "check",
		Short: "adopt の後の機械の点検 (read-only)。error の項目があれば exit code 1",
		Long: "dream の adopt の後に、判断の要らない点検を回す。何も直さない。\n" +
			"項目を error と warning に分けて 1 行ずつ stdout に出し、error が 1 件でもあれば exit code 1 で終わる。\n" +
			"--json でも同じ。点検の項目は agents-daemon:dream skill の references/cli.md にある。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			pol, err := env.policy()
			if err != nil {
				return err
			}
			if skillsDir == "" {
				skillsDir = filepath.Join(env.claudeDir, "skills")
			}
			if pluginsFile == "" {
				pluginsFile = filepath.Join(env.claudeDir, "plugins", "installed_plugins.json")
			}
			opts.SkillDirs = append([]string{skillsDir}, pol.SkillDirs...)
			opts.PluginsFile = pluginsFile
			opts.ClaudeDir = env.claudeDir
			opts.Cwd = env.cwd
			opts.Stdout = textOut(cmd)
			res, err := check.Run(opts)
			if err != nil {
				return err
			}
			if err := writeJSON(cmd, res); err != nil {
				return err
			}
			if res.Failed() {
				return errors.New("dream check: error の項目がある")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Project, "project", "", "対象 project (canonical name または絶対パス、省略時は cwd)")
	f.StringVar(&opts.MemoryDir, "memory-dir", "", "memory ディレクトリ (省略時は <Claude Code の設定ディレクトリ>/projects/<project>/memory)")
	f.StringVar(&skillsDir, "skills-dir", "", "SKILL.md を点検する skill の置き場 (省略時は <Claude Code の設定ディレクトリ>/skills。規約の skillDirs も見る)")
	f.StringVar(&pluginsFile, "plugins-file", "", "名前空間つきの skill 名を引く Claude Code の installed_plugins.json (省略時は <Claude Code の設定ディレクトリ>/plugins/installed_plugins.json)")
	return cmd
}

// newDreamPolicyCmd は config.json の dream.policy が指す規約を合わせた結果を出す。dream skill が
// 行き先の規則を読む口と、利用者が規約のファイルを確かめる口を兼ねる。
func newDreamPolicyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "policy",
		Short: "config.json の dream.policy が指す規約を合わせて JSON で出す",
		Long: "config.json の dream.policy が指す規約のファイルを順に読んで合わせ、JSON で stdout に出す。\n" +
			"キーが無ければ空の規約 ({}) を出す。読めない・壊れている規約があればエラーで止まる。\n" +
			"規約のファイルの形は agents-daemon:dream skill の references/policy.md にある。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			pol, err := env.policy()
			if err != nil {
				return err
			}
			return jsonflag.Write(cmd.OutOrStdout(), pol)
		},
	}
}

// dreamEnv は dream の各 phase が共通に要る環境由来の値。
type dreamEnv struct {
	home       string
	cwd        string
	stateDir   string
	logDir     string
	configFile string
	claudeDir  string // Claude Code の設定ディレクトリ ($CLAUDE_CONFIG_DIR か ~/.claude)
}

// PolicySources は doctor が dream の規約を点検する口。読めた規約のパスを返し、読めなければ理由を返す。
func PolicySources() ([]string, error) {
	env, err := resolveDreamEnv()
	if err != nil {
		return nil, err
	}
	pol, err := env.policy()
	if err != nil {
		return nil, err
	}
	return pol.Sources, nil
}

// policy は config.json の dream.policy が指す規約を読む。キーが無ければ空の規約。
func (e dreamEnv) policy() (policy.Policy, error) {
	return policy.FromConfig(e.configFile, e.home)
}

// resolveDreamEnv は home・cwd・state とログのディレクトリを環境から 1 回で解決する。
// cwd は取れなくてもよい (project を flag で指定する phase がある) ので空で続ける。
func resolveDreamEnv() (dreamEnv, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return dreamEnv{}, err
	}
	p, err := apppath.FromEnv()
	if err != nil {
		return dreamEnv{}, err
	}
	claudeDir, err := apppath.ClaudeConfigDir()
	if err != nil {
		return dreamEnv{}, err
	}
	cwd, _ := os.Getwd()
	return dreamEnv{
		home: home, cwd: cwd, stateDir: dream.Dir(p.StateDir()), logDir: filepath.Dir(p.LogFile()),
		configFile: p.ConfigFile(), claudeDir: claudeDir,
	}, nil
}

func newDreamHarvestCmd() *cobra.Command {
	var opts harvest.Opts
	var detach bool
	cmd := &cobra.Command{
		Use:   "harvest",
		Short: "Phase 1: session JSONL → harvest jsonl (PII 除去済み)",
		Long: "Claude Code の session JSONL を走査し、PII を除去して state の dream/harvest/YYYY-MM-DD.jsonl に\n" +
			"集約する。cwd 非依存で動作する (Stop hook から任意 project 下で呼ばれる)。\n" +
			"書き込みの前に dream/ 配下の保持期間を過ぎたファイルを消す。\n" +
			harvest.DetachFlag + " は Stop hook 用で、同じ引数の自分を detach 起動して即座に戻る。子の stderr は\n" +
			"logs/dream-harvest.log に残り、成功すれば何も書かない。",
		Args: cobra.NoArgs,
		// 失敗の行には時刻を付ける。stderr が hook 経由でログに流れたとき、いつの失敗か分かるようにするため。
		// cobra の "Error: " は出さず、main が返り値を 1 行だけ印字する。
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if detach && jsonflag.Enabled(cmd) {
				return jsonflag.Reject(cmd, harvest.DetachFlag)
			}
			sum, err := runDreamHarvest(opts, detach)
			if err != nil {
				return fmt.Errorf("%s dream harvest: %w", time.Now().Format(time.RFC3339), err)
			}
			return writeJSON(cmd, sum)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.ProjectsDir, "projects-dir", "", "Claude Code プロジェクトディレクトリ (省略時は <Claude Code の設定ディレクトリ>/projects)")
	f.IntVar(&opts.Days, "days", 14, "走査する直近日数 (mtime ベース)")
	f.StringVar(&opts.ProjectGlob, "project-glob", "", "特定プロジェクトに絞る (canonical name の substring 一致)")
	f.BoolVar(&opts.Incremental, "incremental", false, "前回 harvest 以降に更新されたセッションのみ処理")
	f.BoolVar(&detach, strings.TrimPrefix(harvest.DetachFlag, "--"), false, "同じ引数で自分を detach 起動し、待たずに戻る (Stop hook 用)")
	f.BoolVarP(&opts.Verbose, "verbose", "v", false, "処理サマリを stderr に出力")
	return cmd
}

// runDreamHarvest は detach なら自分を再起動して戻り、そうでなければこのプロセスで harvest を回す。
func runDreamHarvest(opts harvest.Opts, detach bool) (harvest.Summary, error) {
	env, err := resolveDreamEnv()
	if err != nil {
		return harvest.Summary{}, err
	}
	if detach {
		return harvest.Summary{}, harvest.Detach(os.Args[1:], env.logDir)
	}
	pol, err := env.policy()
	if err != nil {
		return harvest.Summary{}, err
	}
	opts.PII = pol.PII
	opts.ClaudeDir = env.claudeDir
	opts.FS = statefs.OS()
	opts.StateDir = env.stateDir
	opts.Stderr = os.Stderr
	return harvest.Run(opts)
}

// writeJSON は --json のときだけ v を stdout に書く。文字の出力は各 phase が自分で書く (--verbose の stderr、
// adopt と forget の stdout)。
func writeJSON(cmd *cobra.Command, v any) error {
	if !jsonflag.Enabled(cmd) {
		return nil
	}
	return jsonflag.Write(cmd.OutOrStdout(), v)
}

// textOut は phase が文字を書く stdout。--json のときは JSON だけを出すので捨てる。
func textOut(cmd *cobra.Command) io.Writer {
	if jsonflag.Enabled(cmd) {
		return io.Discard
	}
	return cmd.OutOrStdout()
}

func newDreamMineCmd() *cobra.Command {
	var opts mine.Opts
	cmd := &cobra.Command{
		Use:   "mine",
		Short: "Phase 2: harvest + memory + skill → candidates.jsonl",
		Long: "harvest 済みセッションと対象 project の feedback memory・skill 本体を照合して、\n" +
			"skill 本体反映の migration 候補と重複 memory 削除候補を dream/candidates/<slug>-<date>.jsonl に出す。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			pol, err := env.policy()
			if err != nil {
				return err
			}
			opts.FS = statefs.OS()
			opts.ExtraSkillDirs = pol.SkillDirs
			opts.SkillNamePrefixes = pol.SkillNamePrefixes
			opts.ClaudeDir = env.claudeDir
			opts.Cwd = env.cwd
			opts.StateDir = env.stateDir
			opts.Stderr = cmd.ErrOrStderr()
			sum, err := mine.Run(opts)
			if err != nil {
				return err
			}
			return writeJSON(cmd, sum)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Project, "project", "", "対象 project (canonical name または絶対パス、省略時は cwd)")
	f.StringVar(&opts.HarvestDir, "harvest-dir", "", "harvest ログのディレクトリ (省略時は state の dream/harvest)")
	f.StringVar(&opts.MemoryDir, "memory-dir", "", "feedback memory のディレクトリ (省略時は <Claude Code の設定ディレクトリ>/projects/<project>/memory)")
	f.StringVar(&opts.SkillsDir, "skills-dir", "", "skill 本体のディレクトリ (省略時は <Claude Code の設定ディレクトリ>/skills)")
	f.StringVar(&opts.Date, "date", "", "candidates 出力ファイルの日付 (YYYY-MM-DD, 省略時は今日)")
	f.BoolVarP(&opts.Verbose, "verbose", "v", false, "処理サマリを stderr に出力")
	return cmd
}

func newDreamStageCmd() *cobra.Command {
	var opts stage.Opts
	cmd := &cobra.Command{
		Use:   "stage",
		Short: "Phase 6: candidates → Markdown レポート",
		Long: "mine が出力した candidates.jsonl を読み、user 承認 gate 用の Markdown レポートを\n" +
			"cwd の tmp/dream/YYYY-MM-DD-<slug>.md に生成する。LLM 呼び出しなし。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			opts.FS = statefs.OS()
			opts.Cwd = env.cwd
			opts.StateDir = env.stateDir
			opts.Stderr = cmd.ErrOrStderr()
			sum, err := stage.Run(opts)
			if err != nil {
				return err
			}
			return writeJSON(cmd, sum)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Project, "project", "", "対象 project (canonical name または絶対パス)、省略時はエラー")
	f.StringVar(&opts.Date, "date", "", "candidates 対象日 (YYYY-MM-DD, 省略時は今日)")
	f.StringVar(&opts.CandidatesFile, "candidates", "", "candidates.jsonl のパス (省略時は state の dream/candidates/<slug>-<date>.jsonl)")
	f.StringVar(&opts.OutFile, "out", "", "レポートの出力先 (省略時は ./tmp/dream/<date>-<slug>.md)")
	f.BoolVarP(&opts.Verbose, "verbose", "v", false, "処理サマリを stderr に出力")
	return cmd
}

func newDreamAdoptCmd() *cobra.Command {
	var opts adopt.Opts
	cmd := &cobra.Command{
		Use:   "adopt",
		Short: "Phase 7: candidate → git branch + 手順書",
		Long: "candidate ID を受け取り、対象 skill/memory の実体 repo で作業ブランチ dream/YYYY-MM-DD-<slug> を\n" +
			"作成し、LLM/user が Edit + commit するための手順を stdout に出力する。\n" +
			"push は user 明示指示まで保留 (自動 push なし)。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			opts.FS = statefs.OS()
			opts.StateDir = env.stateDir
			opts.Stdout = textOut(cmd)
			opts.Stderr = cmd.ErrOrStderr()
			plan, err := adopt.Run(opts)
			if err != nil {
				return err
			}
			return writeJSON(cmd, plan)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.CandidateID, "candidate", "", "対象 candidate ID (必須)")
	f.StringVar(&opts.CandidatesFile, "candidates", "", "candidates.jsonl のパス (省略時は auto-resolve)")
	f.StringVar(&opts.Project, "project", "", "対象 project (canonical name または絶対パス。candidates ファイル自動解決に必要)")
	f.StringVar(&opts.Date, "date", "", "candidates 対象日 (YYYY-MM-DD, 省略時は今日)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "branch 作成を skip し、コマンドだけ表示")
	return cmd
}

func newDreamForgetCmd() *cobra.Command {
	var opts forget.Opts
	cmd := &cobra.Command{
		Use:   "forget <memory-name>...",
		Short: "Phase 4: auto memory を削除し MEMORY.md の索引からも除く",
		Long: "指定した auto memory を memory ディレクトリから削除し、MEMORY.md の該当索引行も除去する。\n" +
			"削除対象は memory ディレクトリ直下の .md に限定され、MEMORY.md 自体と、ディレクトリ外を指す名前は拒否する。\n" +
			"1 件でも解決できない名前があれば何も削除しない。\n" +
			"~/.claude/projects/** は sandbox の保護対象なので、このコマンドは sandbox の外で動かす\n" +
			"(settings の sandbox.excludedCommands。agents-daemon:setup skill)。",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveDreamEnv()
			if err != nil {
				return err
			}
			opts.FS = statefs.OS()
			opts.Names = args
			opts.ClaudeDir = env.claudeDir
			opts.Cwd = env.cwd
			opts.Stdout = textOut(cmd)
			opts.Stderr = cmd.ErrOrStderr()
			res, err := forget.Run(opts)
			if err != nil {
				return err
			}
			return writeJSON(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Project, "project", "", "対象 project (canonical name または絶対パス、省略時は cwd)")
	f.StringVar(&opts.MemoryDir, "memory-dir", "", "memory ディレクトリ (省略時は <Claude Code の設定ディレクトリ>/projects/<project>/memory)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "削除せず対象だけ表示する")
	return cmd
}
