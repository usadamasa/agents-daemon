// Package daemoncli は daemon のライフサイクル (daemon、stop、update) と、読むだけの診断 (status、logs、doctor、inspect、
// simulate)、daemon が上限の待機で読む記録を書く hook 用のコマンド (ingest-turn-failure、ingest-quota-resume) の組み立てを持つ。
package daemoncli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/jsonflag"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon/launch"
)

// Commands は root に登録するコマンド。
func Commands() []*cobra.Command {
	return []*cobra.Command{
		newDaemonCmd(), newStatusCmd(), newLogsCmd(), newStopCmd(), newUpdateCmd(), newDoctorCmd(), newInspectCmd(), newSimulateCmd(),
		newIngestTurnFailureCmd(), newIngestQuotaResumeCmd(),
	}
}

// newDaemonCmd は `agents-daemon daemon` を組み立てる。
func newDaemonCmd() *cobra.Command {
	var ensure bool
	var foreground bool
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "監視デーモンを起動する",
		Long: "--ensure は SessionStart hook から呼ばれる想定で、生存している daemon が\n" +
			"既にあれば即座に戻り (exit 0)、無ければこのバイナリを detach 起動して戻る。\n" +
			"hook を絶対にブロックしないための挙動。rex の block の外では\n" +
			"監視する block が無いので、stderr に 1 行出して何もせずに戻る。\n" +
			"--foreground はこのプロセス自身でループを回す (デバッグ・テスト用)。\n" +
			"どちらか一方を必ず指定する。--json は --ensure が何をしたか (started、already_running、\n" +
			"outside_rex) を出す。--foreground は出力を持たないので --json と併用できない。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if ensure == foreground {
				return errors.New("--ensure か --foreground のどちらか一方を指定してください")
			}
			if foreground && jsonflag.Enabled(cmd) {
				return jsonflag.Reject(cmd, "--foreground")
			}
			report := func(action launch.Action) error {
				if !jsonflag.Enabled(cmd) {
					return nil
				}
				return jsonflag.Write(cmd.OutOrStdout(), launch.Report{Action: action})
			}
			if _, err := backend.Detect(os.Getenv); err != nil {
				if ensure && errors.Is(err, backend.ErrNoRexSession) {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "agents-daemon: %v。daemon は起動しません\n", err)
					return report(launch.OutsideRex)
				}
				return err
			}

			p, err := apppath.FromEnv()
			if err != nil {
				return err
			}

			if foreground {
				return daemon.RunForeground(cmd.Context(), p, dryRun)
			}
			action, err := launch.Ensure(p, dryRun)
			if err != nil {
				return err
			}
			return report(action)
		},
	}
	cmd.Flags().BoolVar(&ensure, "ensure", false, "生存している daemon が無ければ detach 起動する")
	cmd.Flags().BoolVar(&foreground, "foreground", false, "このプロセス自身でループを回す (デバッグ用)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "検知と判定は行うが、pane への送信とラベル更新をしない")
	return cmd
}
