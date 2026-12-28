package main

import (
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/daemoncli"
	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/depscli"
	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/dreamcli"
	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/jsonflag"
	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/parkcli"
	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statuslinecli"
)

// devVersion は、建てた元の plugin の version が分からないバイナリが名乗る名前。
const devVersion = "dev"

// executable は実行ファイルのパスを返す。テストが差し替える。
var executable = os.Executable

// version は建てた元の plugin の version を返す。実行ファイルの隣の stamp (<実行ファイル>.version) を読む。
// stamp は hooks/build-daemon.sh がバイナリを置いた後に書く。無い・読めない・空なら dev を名乗る
// (go run や task build で建てたバイナリ)。
//
// バイナリには version を埋め込まない。埋めると同じソースでも version ごとに byte 列が変わり、Release に載せた
// ビルド済みのバイナリを、plugin と一緒に配る sha256 (release-binaries.sha256) と照合できなくなる。
func version() string {
	exe, err := executable()
	if err != nil {
		return devVersion
	}
	b, err := os.ReadFile(exe + ".version") // #nosec G304 G703 -- 自分の実行ファイルの隣の stamp だけを読む
	if err != nil {
		return devVersion
	}
	if v := strings.TrimSpace(string(b)); v != "" {
		return v
	}
	return devVersion
}

// newRootCmd は agents-daemon の root cobra コマンドを組み立てる。
// テストでも呼べるように関数化してある。
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "agents-daemon",
		Short: "Claude Code のセッションのそばに常駐し、セッションの中からはできないことを背後で担う",
		Long: "agents-daemon は Claude Code のセッション群のそばに 1 プロセスだけ常駐し、\n" +
			"セッションの中からはできないこと (セッションを跨いだ状態の集約、時間で動く掃除、\n" +
			"端末多重化ツール rex の block への操作) を背後で担う。",
		SilenceUsage: true,
		// error は main が 1 行だけ出す。cobra にも出させると、detach 起動した daemon の stderr (daemon.log) に
		// 同じ文が 2 行残る。
		SilenceErrors: true,
		Version:       version(),
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "建てた元の plugin の version を表示する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if jsonflag.Enabled(cmd) {
				return jsonflag.Write(cmd.OutOrStdout(), map[string]string{"version": version()})
			}
			cmd.Println(version())
			return nil
		},
	})
	// グローバルオプションは --json だけ。非対応はコマンドが Annotations で宣言する (jsonflag)。
	jsonflag.Add(root)
	// コマンドの組み立ては機能ごとの <family>cli が持ち、ここは登録だけにする。
	for _, family := range [][]*cobra.Command{
		daemoncli.Commands(), statuslinecli.Commands(), depscli.Commands(), parkcli.Commands(), dreamcli.Commands(),
	} {
		root.AddCommand(family...)
	}
	return root
}
