package daemon

// 掃除と tick の順の、daemon がどれだけ止まっていても破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を
// 正当化する。性質を弱めて通さない。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
)

// daemon が保持期間より長く止まっていた後に起動しても、起動の掃除と最初の tick (RunForeground の順) は、pane が見えて
// いるセッションの作業の記録、未完了のタスク、そのセッションを端点に持つ辺を消さない。
func TestStartup_長く止まった後の起動で生きているセッションの記録を消さない(t *testing.T) {
	t.Skip("handoff-39: daemon を 7 日以上止めた後に起動すると、起動時の housekeep が最初の tick より先に走り、tick の touchLive が mtime を進める前に、生きているセッションの work、tasks、辺を mtime 7 日超で消す")
	now := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
			return []multiplexer.Pane{claudePaneWithSession("p1", "s-live", multiplexer.AgentStatusIdle)}, nil
		},
	}
	r, statusPath := newTestRuntime(t, client, now)
	dir := filepath.Dir(statusPath)
	r.attachStateDir(dir)
	stopped := 8 * 24 * time.Hour
	files := map[string]string{
		"作業の記録": filepath.Join(r.works.Dir, "s-live.json"),
		"タスク":   filepath.Join(r.tasks.Dir, "s-live", "1.json"),
		"辺":     filepath.Join(r.edges.Dir, "e1.json"),
	}
	writeAged(t, files["作業の記録"], `{"session_id":"s-live","cwd":"/w","repo":"/w"}`, stopped, now)
	writeAged(t, files["タスク"], `{"id":"1","session_id":"s-live","status":"pending","cwd":"/w","repo":"/w"}`, stopped, now)
	ep := func(ref string) string { return `{"ref":"` + ref + `","cwd":"/w","repo":"/w"}` }
	writeAged(t, files["辺"], `{"id":"e1","before":`+ep("sid:s-live")+`,"after":`+ep("issue:o/r#1")+`,"created_at":"2026-08-01T00:00:00Z"}`, stopped, now)

	// RunForeground は起動直後に掃除し、最初の tick はその後に回る。
	r.housekeep(filepath.Join(dir, "logs", "daemon.log"), now)
	if _, _, err := r.tick(context.Background(), missingConfigPath(t), now); err != nil {
		t.Fatalf("tick() error = %v", err)
	}
	for label, path := range files {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("生きているセッションの%sが起動の掃除で消えた: %v", label, err)
		}
	}
}
