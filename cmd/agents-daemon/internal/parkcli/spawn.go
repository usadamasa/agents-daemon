package parkcli

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statecmd"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/rexplace"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/spawn"
)

// newSpawnCmd は `agents-daemon spawn` を組み立てる (spawn)。判定は spawn.Runner が持ち、ここは stdin と設定を
// 渡すだけ。
func newSpawnCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "spawn",
		Short: "stdin の SpawnRequest の本文を最初のターンにした Claude Code のセッションを、repo を cwd にして rex に起こす",
		Long: "peer-sessions skill が peer を起こすとき、依存図のアプリがメモを生きているセッションの無い repo へ渡すときに呼ぶ。\n" +
			"新しいセッションは `claude --session-id <uuid> --model <model> -- <本文>` で起きる。<model> は model の欄、\n" +
			"無ければ Claude Code の settings.json の env." + spawn.SubagentModelKey + " から読む。\n" +
			"fork_from があれば `--resume <fork_from> --fork-session` を足し、元の会話を写した新しいセッションとして起こす。\n" +
			"起こす先は session の欄があればその rex の session のタブ、new_session なら新しい rex の session、\n" +
			"どちらも無ければ起こす側の rex の block の居る session のタブ、rex の block の外なら新しい rex の session。\n" +
			"claude が前景になってから SpawnResult を JSON で出す。待ち切れたときは session を残したまま\n" +
			"foreground=false と detail を出す (error にするのは session を作れなかったときだけ)。\n" +
			"起こせたら、起こした側のセッション (環境の " + operatingSessionEnv + ") と起こしたセッションの組を lineage に書く。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, statecmd.Decoded("SpawnRequest", func(paths apppath.Paths, req protocol.SpawnRequest) (any, error) {
				place, _ := rexplace.FromEnv(os.Getenv)
				spawnReq := spawnCommandRequest(req, place)
				res, err := spawnSession(cmd.Context(), paths, spawnReq)
				if err != nil {
					return nil, err
				}
				recordSpawn(paths.StateDir(), operatingSession(os.Getenv), spawnReq, res, time.Now())
				return res, nil
			}))
		},
	}
}

// spawnCommandRequest は spawn サブコマンドの stdin を spawn.Request にする。起こす側の block (place) の居る
// rex session を足し先の既定にするのはこのサブコマンドだけ。依存図のアプリは launchd から起き、place はゼロ値になる。
func spawnCommandRequest(req protocol.SpawnRequest, place rexplace.Place) spawn.Request {
	return spawn.Request{
		Repo: req.Repo, Prompt: req.Prompt, PromptFile: req.PromptFile, Session: req.Session, NewSession: req.NewSession,
		SessionID: req.SessionID, ForkFrom: req.ForkFrom, Model: req.Model, Label: req.Label, CallerBlock: place.Block,
	}
}

// handSpawnRequest は park hand が起こすセッションの spawn.Request。足し先を持たず、rex の中のセッションから
// 呼ばれても新しい rex session に起こす。
func handSpawnRequest(repo, prompt string) spawn.Request {
	return spawn.Request{Repo: repo, Prompt: prompt}
}

// spawnSession は req のセッションを起こす。依存図のアプリは rex の外で起きるので、rex の block の中かを問わない
// (ConnectRex)。req.Model が空なら settings の subagent 用のモデルを使う。
func spawnSession(ctx context.Context, paths apppath.Paths, req spawn.Request) (spawn.Result, error) {
	client := backend.ConnectRex(sessioncontext.New(paths.StateDir()))
	defer backend.Close(client)
	host, ok := client.(spawn.Host)
	if !ok {
		return spawn.Result{}, errors.New("この backend は session を作れない")
	}
	defaultModel := func() (string, error) {
		configDir, err := apppath.ClaudeConfigDir()
		if err != nil {
			return "", err
		}
		return spawn.SubagentModel(configDir)
	}
	return spawn.Runner{Host: host, DefaultModel: defaultModel}.Run(ctx, req)
}
