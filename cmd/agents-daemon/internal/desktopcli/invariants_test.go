package desktopcli

import (
	"bytes"
	"context"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/runtime/claudesessions"
)

// openCheckHost は rex に session を作らせる時点で、同じセッションが Desktop で開いているかを控える。
type openCheckHost struct {
	*host
	sessions     claudesessions.Store
	openAtCreate []bool
}

func (h *openCheckHost) NewSession(ctx context.Context, label, cwd string, argv []string) (multiplexer.Placement, error) {
	_, open, _ := h.sessions.Find(sid)
	h.openAtCreate = append(h.openAtCreate, open)
	return h.host.NewSession(ctx, label, cwd, argv)
}

// resume が rex で開き直すのは、開き直す時点で同じセッションが Desktop で開いていないときだけ
// (同じセッションを 2 つの process で開かない)。
func TestResume_Desktopで開いているセッションを開き直さない(t *testing.T) {
	t.Skip("Find が Desktop のセッションを閉じていると読んだ直後に、利用者が Desktop で同じセッションを開くと、" +
		"resume は rex で開き直し、同じセッションが 2 つの process で開く。" +
		"開き直す直前に確かめ直すので、この fake (2 回目の Find から開いている) では通るが、確かめ直しから rex が session を" +
		"作るまでの窓は残る。Desktop に「閉じていれば開く」の条件付きの操作が無く、窓を閉じられない。")
	// Find の 1 回目は閉じている。その後に Desktop で開いた (process が生きている)。
	calls := 0
	alive := func(int) bool {
		calls++
		return calls > 1
	}
	r, h, _ := fixture(t, map[string]string{"93176.json": desktopEntry}, alive)
	check := &openCheckHost{host: h, sessions: r.sessions}
	r.runner.Host = check
	if _, err := r.run(context.Background(), &bytes.Buffer{}, sid, "", 0); err != nil {
		t.Logf("run() error = %v", err)
	}
	for i, open := range check.openAtCreate {
		if open {
			t.Fatalf("%d 回目の rex の session を作る時点で、同じセッションが Desktop で開いている", i+1)
		}
	}
}
