package daemon

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
)

// pane が見えている (生きている) セッションの block と session の対応の記録 (context/) は、statusline の描画が
// 何日止まっていても、保持期間の掃除で消えない。
func TestHousekeep_生きているセッションのcontextを消さない(t *testing.T) {
	base := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	for seed := range 40 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		age := time.Duration(r.IntN(30*24)) * time.Hour
		if seed == 0 {
			age = sessioncontext.Retention + 24*time.Hour
		}
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
				return []multiplexer.Pane{claudePaneWithSession("p1", "s-live", multiplexer.AgentStatusIdle)}, nil
			},
		}
		rt, statusPath := newTestRuntime(t, client, base)
		dir := filepath.Dir(statusPath)
		rt.attachStateDir(dir)
		writeContextSidecar(t, rt, "s-live", map[string]any{
			"observed_at": base.Add(-age).Unix(), "multiplexer": map[string]any{"kind": "rex", "block": "block:1"},
		})
		contextFile := filepath.Join(rt.store.Context.Dir, "s-live.json")
		workFile := filepath.Join(rt.works.Dir, "s-live.json")
		touchAged(t, rt.fs, workFile, age, base)
		mtime := base.Add(-age)
		if err := rt.fs.Chtimes(contextFile, mtime, mtime); err != nil {
			t.Fatal(err)
		}

		if _, _, err := rt.tick(context.Background(), missingConfigPath(t), base); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		rt.housekeep(filepath.Join(dir, "logs", "daemon.log"), base)

		if _, err := rt.fs.Stat(workFile); err != nil {
			t.Fatalf("seed %d: 生きているセッションの作業の記録が消えた (入力の生成を見直す): %v", seed, err)
		}
		if _, err := rt.fs.Stat(contextFile); err != nil {
			t.Fatalf("seed %d: statusline の描画が %v 止まった生きているセッションの context が消えた: %v", seed, age, err)
		}
	}
}

// daemon は Claude の pane が 0 件の tick が続いた長さ (続きの最初の tick から) が idleShutdownMinutes に届いた tick で
// 終わり、それより前には終わらない。Claude の pane が 1 件でも見えた tick で続きは切れる。pane list の取得に失敗した
// tick は続きを切りも始めもしない。
func TestDaemonRuntimeTick_Claudeのpaneが無い時間が続いたときだけ終わる(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	errList := errors.New("pane list failed")
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		idle := time.Duration(1+r.IntN(15)) * time.Minute
		var panes []multiplexer.Pane
		var listErr error
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return panes, listErr },
		}
		now := base
		rt, statusPath := newTestRuntime(t, client, now)
		cfgPath := writeConfig(t, rt, statusPath, fmt.Sprintf(`{"idleShutdownMinutes": %d}`, int(idle/time.Minute)))
		advances := []time.Duration{0, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, idle}
		var runStart time.Time // ゼロ値は 0 件の続きの外
		var trace []string
		errStreak := 0
		for tick := range 80 {
			now = now.Add(advances[r.IntN(len(advances))])
			panes, listErr = nil, nil
			claude := false
			switch k := r.IntN(10); {
			case k == 0 && errStreak < 5:
				listErr = errList
			case k <= 2:
				claude = true
				panes = []multiplexer.Pane{claudePane("p1", multiplexer.AgentStatusIdle)}
				if r.IntN(2) == 0 {
					panes = append(panes, nonClaudePane("p2"))
				}
			case k == 3:
				panes = []multiplexer.Pane{nonClaudePane("p2")}
			}
			if listErr != nil {
				errStreak++
			} else {
				errStreak = 0
			}
			trace = append(trace, fmt.Sprintf("%s:claude=%v,err=%v", now.Format("15:04:05"), claude, listErr != nil))

			want := false
			switch {
			case listErr != nil:
			case claude:
				runStart = time.Time{}
			case runStart.IsZero():
				runStart = now
			default:
				want = now.Sub(runStart) >= idle
			}

			shutdown, _, _ := rt.tick(context.Background(), cfgPath, now)
			if shutdown != want {
				t.Fatalf("seed %d tick %d (idle %v、0 件の続きの最初 %v): shutdown=%v, want %v\n  trace=%v",
					seed, tick, idle, runStart, shutdown, want, trace)
			}
			if shutdown {
				break
			}
		}
	}
}
