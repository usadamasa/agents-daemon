package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
	"github.com/usadamasa/agents-daemon/internal/runtime/config"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/turnfailure"
	"github.com/usadamasa/agents-daemon/internal/unloggedtest"
)

// 1 つの上限の出来事 (同じ transcript の entry) に対する再開の送信は、pane の列挙からその pane が一時的に欠けても、
// 合わせて maxRetries 回で打ち切られる。
func TestDaemonRuntimeTick_列挙から欠けても再開の送信はmaxRetries回まで(t *testing.T) {
	unloggedtest.Run(t, tickResendsAtMostMaxRetriesWhenUnlisted)
}

func tickResendsAtMostMaxRetriesWhenUnlisted(t *testing.T) {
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

// 上限で止まった turn の失敗の記録 (StopFailure hook が turn の終わりに書く) は、そのセッションの pane が見えている間、
// 上限の待機が明ける時刻 (解除 + margin) まで保持期間の掃除で消えない。待機明けに上限の出来事へ添えるため。
func TestHousekeep_turnの失敗の記録は待機が明けるまで残る(t *testing.T) {
	unloggedtest.Run(t, housekeepKeepsTurnFailureUntilWake)
}

func housekeepKeepsTurnFailureUntilWake(t *testing.T) {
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

		// 上限で止まった pane は待機明けまで見えている。
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
				return []multiplexer.Pane{claudePaneWithSession("p1", "sid-1", multiplexer.AgentStatusIdle)}, nil
			},
		}
		rt, statusPath := newTestRuntime(t, client, entryAt)
		dir := filepath.Dir(statusPath)
		rt.attachStateDir(dir)
		rec, _ := json.Marshal(turnfailure.Record{SessionID: "sid-1", Error: "rate_limit", ObservedAt: entryAt})
		writeAged(t, filepath.Join(rt.turnFailures.Dir, "sid-1.json"), string(rec), 0, entryAt)
		if got, err := rt.turnFailures.Load("sid-1"); err != nil || got == nil {
			t.Fatalf("seed %d: turn の失敗の記録を読めない (入力の生成を見直す): %v %v", seed, got, err)
		}
		cfgPath := missingConfigPath(t)
		tickThenHousekeep := func(at time.Time) {
			if _, _, err := rt.tick(context.Background(), cfgPath, at); err != nil {
				t.Fatalf("seed %d: tick: %v", seed, err)
			}
			rt.housekeep(filepath.Join(dir, "logs", "daemon.log"), at)
		}

		// 掃除は 1 時間ごとに、tick の後に走る。待機明けの直前の回まで回す。
		for at := entryAt; !at.After(wake); at = at.Add(housekeepInterval) {
			tickThenHousekeep(at)
		}
		tickThenHousekeep(wake)

		if got, _ := rt.turnFailures.Load("sid-1"); got == nil {
			t.Fatalf("seed %d: %s の上限 (解除は entry の %v 後) の待機が明ける %v に、turn の失敗の記録が消えている", seed, kind, untilReset, wake)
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
		cfgPath := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(cfgPath, fmt.Appendf(nil, `{"idleShutdownMinutes": %d}`, int(idle/time.Minute)), 0o600); err != nil {
			t.Fatal(err)
		}
		var panes []multiplexer.Pane
		var listErr error
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return panes, listErr },
		}
		now := base
		rt, _ := newTestRuntime(t, client, now)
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

// limitEventQuiet は上限の出来事として残さない Outcome (静かな tick と、Claude でなくなった pane)。
var limitEventQuiet = []string{"monitoring", "still-waiting", "not-claude-agent"}

// 上限の出来事の記録 (limit-events) は、pane の tick の結果が切り替わった tick でだけ 1 行増え、同じ結果が続く間は
// 増えない。送信は 1 回ずつが別の出来事なので、試行回数の違う retried は切り替わりとして数える。
func TestDaemonRuntimeTick_上限の出来事は切り替わったtickでだけ残す(t *testing.T) {
	unloggedtest.Run(t, tickRecordsLimitEventOnlyOnChange)
}

func tickRecordsLimitEventOnlyOnChange(t *testing.T) {
	const transcriptLimited2 = `{"type":"assistant","uuid":"0f3c9a7e-2b4d-4c6e-8a1b-3d5f7e9a1c2b","timestamp":"2026-10-04T12:40:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"You've hit your session limit · resets 2:30am (Asia/Tokyo)"}]},"quotaLimits":{"status":"rejected","resetsAt":1791131400,"rateLimitType":"five_hour","overageStatus":"rejected"},"error":"rate_limit","isApiErrorMessage":true,"apiErrorStatus":429,"version":"2.1.289"}`
	transcripts := []string{transcriptLimited, transcriptLimited, transcriptLimited2, transcriptIdle}
	screens := []string{
		"⏺ You've hit your session limit · resets 9:30pm (Asia/Tokyo)\n❯ \n",
		"Usage limit has reset · press enter to continue\n",
		"Usage limit reached · continuing automatically at 5:00pm · esc or type to cancel\n",
		"⚠ Session limit reached · Retrying in 3h 12m (5pm) · attempt 4/10\n",
	}
	statuses := []multiplexer.AgentStatus{multiplexer.AgentStatusIdle, multiplexer.AgentStatusIdle, multiplexer.AgentStatusError, multiplexer.AgentStatusWorking}
	advances := []time.Duration{5 * time.Second, 31 * time.Second, 61 * time.Second, 10 * time.Minute, time.Hour}
	errRead, errSend := errors.New("read failed"), errors.New("send failed")
	reached := map[string]bool{}
	for seed := range 25 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		var pane multiplexer.Pane
		var screen string
		var readErr, sendErr error
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return []multiplexer.Pane{pane}, nil },
			PaneReadFunc: func(context.Context, string, multiplexer.PaneReadOptions) (string, error) { return screen, readErr },
			// 送信の失敗は文面の送信だけで起こす (Enter の失敗は同じ send-error でも別の error の文になる)。
			SendTextFunc: func(context.Context, string, string) error { return sendErr },
		}
		now := transcriptResetsAt.Add(-30 * time.Minute)
		rt, statusPath := newTestRuntime(t, client, now)
		cfgPath := missingConfigPath(t)
		prevKey, before := "", 0
		var trace []string
		for tick := range 40 {
			now = now.Add(advances[r.IntN(len(advances))])
			pane = claudePaneWithSession("p1", "sid-1", statuses[r.IntN(len(statuses))])
			if r.IntN(6) == 0 {
				pane.AgentStatus, pane.AgentKind = multiplexer.AgentStatusBlocked, multiplexer.AgentKindPermission
			}
			screen = screens[r.IntN(len(screens))]
			readErr, sendErr = nil, nil
			if r.IntN(8) == 0 {
				readErr = errRead
			}
			if r.IntN(6) == 0 {
				sendErr = errSend
			}
			writeTranscript(t, rt, "sid-1", transcripts[r.IntN(len(transcripts))])

			if _, _, err := rt.tick(context.Background(), cfgPath, now); err != nil {
				t.Fatalf("seed %d tick %d: %v", seed, tick, err)
			}
			snap, err := daemonstate.ReadStatusSnapshot(statusPath)
			if err != nil || snap == nil || len(snap.Panes) != 1 {
				t.Fatalf("seed %d tick %d: status.json を読めない: %v %+v", seed, tick, err, snap)
			}
			st := snap.Panes[0]
			key := st.LastOutcome
			if key == "retried" {
				key = fmt.Sprintf("%s|%d", key, st.Attempts)
			}
			trace = append(trace, key)
			reached[st.LastOutcome] = true
			total := len(readLimitEvents(t, rt))
			added := total - before
			before = total
			want := 0
			if key != prevKey && !slices.Contains(limitEventQuiet, st.LastOutcome) {
				want = 1
			}
			if added != want {
				t.Fatalf("seed %d tick %d: limit-events が %d 行増えた, want %d (前の結果 %q、今の結果 %q)\n  trace=%v",
					seed, tick, added, want, prevKey, key, trace)
			}
			prevKey = key
		}
	}
	for _, outcome := range []string{"waiting", "retried", "resume-enter", "still-waiting", "read-error", "send-error", "recovered-by-user"} {
		if !reached[outcome] {
			t.Errorf("Outcome %s に一度も至らなかった (入力の生成を見直す)", outcome)
		}
	}
}
