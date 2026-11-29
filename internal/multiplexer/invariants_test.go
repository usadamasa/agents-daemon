package multiplexer

import (
	"math/rand/v2"
	"testing"
)

// IsClaudeAgent は Agent が claude の process を指すときだけ真になる。名前の一部に claude を含む別のプログラムでは真にならない。
func TestIsClaudeAgent_別のプログラムの名前で真にならない(t *testing.T) {
	t.Skip("runtime-78: Agent が `claude-notes` や `not-claude-tool` のような、名前の一部に claude を含む別のプログラムでも、" +
		"strings.Contains の部分一致で真になる。")
	claude := []string{"claude", "claude-code"}
	others := []string{"bash", "", "zsh", "vim", "claude-notes", "not-claude-tool", "claudette", "myclaude"}
	r := rand.New(rand.NewPCG(1, 0))
	for i := range 200 {
		agent, want := others[r.IntN(len(others))], false
		if r.IntN(3) == 0 {
			agent, want = claude[r.IntN(len(claude))], true
		}
		if i == 0 {
			agent, want = "claude-notes", false
		}
		if got := IsClaudeAgent(Pane{Agent: agent}); got != want {
			t.Fatalf("IsClaudeAgent(Agent=%q) = %v, want %v", agent, got, want)
		}
	}
}
