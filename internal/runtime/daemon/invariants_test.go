package daemon

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
	"github.com/usadamasa/agents-daemon/internal/runtime/config"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/turnfailure"
)

// 1 つの上限の出来事 (同じ transcript の entry) に対する再開の送信は、pane の列挙からその pane が一時的に欠けても、
// 合わせて maxRetries 回で打ち切られる。
func TestDaemonRuntimeTick_列挙から欠けても再開の送信はmaxRetries回まで(t *testing.T) {
	t.Skip("runtime-20: maxRetries 回送って打ち切った pane が 1 tick だけ PaneList から欠けると、forgetUnseen が" +
		"状態を捨て、次の tick で同じ上限の entry から Attempts 0 で待機に入り直して、再開をもう 1 巡送る。")
	maxRetries := config.Default().MaxRetries
	for seed := range 60 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		pane := claudePaneWithSession("p1", "sid-limited", multiplexer.AgentStatusIdle)
		listed := true
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
				if !listed {
					return nil, nil
				}
				return []multiplexer.Pane{pane}, nil
			},
			PaneReadFunc: func(context.Context, string, multiplexer.PaneReadOptions) (string, error) {
				return "⏺ You've hit your session limit · resets 9:30pm (Asia/Tokyo)\n\n❯ \n", nil
			},
		}
		now := transcriptResetsAt.Add(time.Minute)
		rt, _ := newTestRuntime(t, client, now)
		writeTranscript(t, rt, "sid-limited", transcriptLimited)
		cfgPath := missingConfigPath(t)
		var drops []int
		for tick := range 4 * (maxRetries + 2) {
			listed = r.IntN(6) != 0
			if seed == 0 {
				// 打ち切った後に 1 tick だけ欠ける。
				listed = tick != 2*(maxRetries+2)
			}
			if !listed {
				drops = append(drops, tick)
			}
			if _, _, err := rt.tick(context.Background(), cfgPath, now); err != nil {
				t.Fatalf("seed %d tick %d: %v", seed, tick, err)
			}
			now = now.Add(61 * time.Second)
		}
		sends := 0
		for _, c := range client.Calls {
			if strings.HasPrefix(c, "SendText:") {
				sends++
			}
		}
		if sends > maxRetries {
			t.Fatalf("seed %d: 同じ上限の entry へ再開を %d 回送った (maxRetries %d、欠けた tick %v)", seed, sends, maxRetries, drops)
		}
	}
}

// pane が見えている (生きている) セッションの block と session の対応の記録 (context/) は、statusline の描画が
// 何日止まっていても、保持期間の掃除で消えない。
func TestHousekeep_生きているセッションのcontextを消さない(t *testing.T) {
	t.Skip("runtime-24: pane が開いたまま 7 日を超えて statusline が描画されない (idle の) セッションの context/<sid>.json は、" +
		"touchLive が mtime を進めないので保持期間の掃除で消える。")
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
		writeContextSidecar(t, rt.store.Context.Dir, "s-live", map[string]any{
			"observed_at": base.Add(-age).Unix(), "multiplexer": map[string]any{"kind": "rex", "block": "block:1"},
		})
		contextFile := filepath.Join(rt.store.Context.Dir, "s-live.json")
		workFile := filepath.Join(rt.works.Dir, "s-live.json")
		touchAged(t, workFile, age, base)
		mtime := base.Add(-age)
		if err := os.Chtimes(contextFile, mtime, mtime); err != nil {
			t.Fatal(err)
		}

		if _, _, err := rt.tick(context.Background(), missingConfigPath(t), base); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		rt.housekeep(filepath.Join(dir, "logs", "daemon.log"), base)

		if _, err := os.Stat(workFile); err != nil {
			t.Fatalf("seed %d: 生きているセッションの作業の記録が消えた (入力の生成を見直す): %v", seed, err)
		}
		if _, err := os.Stat(contextFile); err != nil {
			t.Fatalf("seed %d: statusline の描画が %v 止まった生きているセッションの context が消えた: %v", seed, age, err)
		}
	}
}

// 上限で止まった turn の失敗の記録 (StopFailure hook が turn の終わりに書く) は、その上限の待機が明ける時刻
// (解除 + margin) まで保持期間の掃除で消えない。待機明けに上限の出来事へ添えるため。
func TestHousekeep_turnの失敗の記録は待機が明けるまで残る(t *testing.T) {
	t.Skip("runtime-25: 週の上限で解除が entry の 24 時間 - 1 秒後なら、待機は entry から 24 時間 + margin 続き、" +
		"turnfailure.Retention (24 時間) で記録が先に消える。")
	margin := time.Duration(config.Default().MarginSeconds) * time.Second
	entryAt := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		// 5 時間の上限は entry から 5 時間以内、週の上限は 24 時間以内 (それより先は待たない) に待機に入り、解除は entry から 7 日以内。
		kind, untilReset := "five_hour", time.Duration(1+r.IntN(5*3600))*time.Second
		if r.IntN(2) == 0 {
			kind, untilReset = "seven_day", time.Duration(1+r.IntN(7*24*3600))*time.Second
		}
		if seed == 0 {
			kind, untilReset = "seven_day", 24*time.Hour-time.Second
		}
		wake := entryAt.Add(untilReset + margin)

		rt, statusPath := newTestRuntime(t, &multiplexerfake.Client{}, entryAt)
		dir := filepath.Dir(statusPath)
		rt.attachStateDir(dir)
		rec, _ := json.Marshal(turnfailure.Record{SessionID: "sid-1", Error: "rate_limit", ObservedAt: entryAt})
		writeAged(t, filepath.Join(rt.turnFailures.Dir, "sid-1.json"), string(rec), 0, entryAt)
		if got, err := rt.turnFailures.Load("sid-1"); err != nil || got == nil {
			t.Fatalf("seed %d: turn の失敗の記録を読めない (入力の生成を見直す): %v %v", seed, got, err)
		}

		// 掃除は 1 時間ごとに走る。待機明けの直前の回まで回す。
		for at := entryAt; !at.After(wake); at = at.Add(housekeepInterval) {
			rt.housekeep(filepath.Join(dir, "logs", "daemon.log"), at)
		}
		rt.housekeep(filepath.Join(dir, "logs", "daemon.log"), wake)

		if got, _ := rt.turnFailures.Load("sid-1"); got == nil {
			t.Fatalf("seed %d: %s の上限 (解除は entry の %v 後) の待機が明ける %v に、turn の失敗の記録が消えている", seed, kind, untilReset, wake)
		}
	}
}
