package depscli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statecmd"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/handoffs"
	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// newHandoffsCmd は `agents-daemon handoffs` を組み立てる (handoffs)。作業を渡した側のセッションの model が、Bash から
// 自分の渡した先の様子を読む。
func newHandoffsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "handoffs",
		Short: "stdin の HandoffsRequest のセッションが spawn か park hand で起こした・渡した先の今の様子を HandoffList で出す",
		Long: "渡した先がさらに起こした先まで含めて、題、状態、出した PR、置いた open のメモを出す。別の repo へ渡した先も載る。\n" +
			"session_id を省くと、呼んだセッション自身 (環境の " + sessionIDEnv + ") の渡した先になる。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, statecmd.Decoded("HandoffsRequest", func(p apppath.Paths, req protocol.HandoffsRequest) (any, error) {
				if req.SessionID == "" {
					req.SessionID = strings.TrimSpace(os.Getenv(sessionIDEnv))
				}
				if req.SessionID == "" {
					return nil, fmt.Errorf("誰の渡した先かを決める %s が環境に無い。Claude Code のセッションの Bash から呼ぶか、stdin に session_id を書く", sessionIDEnv)
				}
				return handoffs.List(p, req)
			}))
		},
	}
}
