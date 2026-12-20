package depscli

import (
	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statecmd"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/peers"
	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// newPeersCmd は `agents-daemon peers` を組み立てる (peers)。同じ repo のセッションを model へ伝える mod
// (hooks/peer-notice.ts) が読む。
func newPeersCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "peers",
		Short: "stdin の PeersRequest の cwd と同じ repo で動いているほかのセッションを RepoPeerList で出す",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, statecmd.Decoded("PeersRequest", func(p apppath.Paths, req protocol.PeersRequest) (any, error) {
				return peers.List(p, req)
			}))
		},
	}
}
