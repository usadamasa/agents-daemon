package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/applog"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
	"github.com/usadamasa/agents-daemon/internal/sessionstate"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// newTestRuntime は daemonRuntime の state、ログ、status.json、設定をメモリ上の FS (r.fs) に置いて組み立てる。
// テストはそれらを r.fs で読み書きする (os で見ると、どのファイルも「無い」になる)。
// repo の鍵は git を起こさずに cwd とする。テストの cwd は git の repo ではないので、git で求めても cwd になる。
func newTestRuntime(t *testing.T, client multiplexerClient, startedAt time.Time) (*daemonRuntime, string) {
	t.Helper()
	dir := "/state"
	fsys := statefsmem.New()
	log := applog.NewLoggerFS(fsys, filepath.Join(dir, "daemon.log"), time.Now)
	t.Cleanup(func() { _ = log.Close() })
	statusPath := filepath.Join(dir, "status.json")
	// sidecar file のディレクトリは置き場を指すだけで作らない。
	// 存在しないディレクトリは「state 無し」として扱われる。
	r := newDaemonRuntime(client, log, statusPath, sessionstate.NewFS(fsys, dir), startedAt)
	r.fs = fsys
	r.repoKey = func(cwd string) string { return cwd }
	// Claude Code の設定ディレクトリ (登録簿) も一時ディレクトリの下に置く。
	r.attachClaudeConfigDir(filepath.Join(dir, "claude"))
	return r, statusPath
}

// writeSessionRegistry は Claude Code の登録簿 (sessions/<pid>.json) を置く。
func writeSessionRegistry(t *testing.T, r *daemonRuntime, pid int, sessionID string) {
	t.Helper()
	if err := r.fs.MkdirAll(r.claudeSessions.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"peer"}`, pid, sessionID)
	if err := statefsmem.WriteFile(r.fs, filepath.Join(r.claudeSessions.Dir, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeContextSidecar は statusline が書く生の形で context/<sid>.json を r.fs に置く。
func writeContextSidecar(t *testing.T, r *daemonRuntime, sessionID string, fields map[string]any) {
	t.Helper()
	dir := r.store.Context.Dir
	if err := r.fs.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("context ディレクトリの作成に失敗: %v", err)
	}
	fields["session_id"] = sessionID
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("context の JSON 化に失敗: %v", err)
	}
	if err := statefsmem.WriteFile(r.fs, filepath.Join(dir, sessionID+".json"), raw, 0o644); err != nil {
		t.Fatalf("context sidecar の書き込みに失敗: %v", err)
	}
}

// readLog は daemon.log を r.fs から読む。
func readLog(t *testing.T, r *daemonRuntime, statusPath string) string {
	t.Helper()
	data, err := statefsmem.ReadFile(r.fs, filepath.Join(filepath.Dir(statusPath), "daemon.log"))
	if err != nil {
		t.Fatalf("ログの読み込みに失敗: %v", err)
	}
	return string(data)
}

func claudePane(paneID string, status multiplexer.AgentStatus) multiplexer.Pane {
	return multiplexer.Pane{
		Agent:       "claude-code",
		AgentStatus: status,
		PaneID:      paneID,
		CWD:         "/tmp/project",
	}
}

func nonClaudePane(paneID string) multiplexer.Pane {
	return multiplexer.Pane{
		Agent:       "bash",
		AgentStatus: multiplexer.AgentStatusIdle,
		PaneID:      paneID,
	}
}

// writeConfig は設定ファイルを r.fs の state の置き場の隣に書き、そのパスを返す。
func writeConfig(t *testing.T, r *daemonRuntime, statusPath, body string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(statusPath), "config.json")
	if err := r.fs.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := statefsmem.WriteFile(r.fs, path, []byte(body), 0o600); err != nil {
		t.Fatalf("設定ファイルの書き込みに失敗: %v", err)
	}
	return path
}

// missingConfigPath は「まだファイルが無い」正常系を意図的に使う場合の共通パス。
// config.Load は os.ErrNotExist をエラー扱いしない。
func missingConfigPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "config.json")
}

func TestDaemonRuntimeTick_NewPaneGetsFreshState(t *testing.T) {
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
			return []multiplexer.Pane{claudePane("p1", multiplexer.AgentStatusIdle)}, nil
		},
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r, _ := newTestRuntime(t, client, now)

	shutdown, _, err := r.tick(context.Background(), missingConfigPath(t), now)
	if err != nil {
		t.Fatalf("tick() error = %v", err)
	}
	if shutdown {
		t.Fatal("tick() shutdown = true, want false")
	}

	if len(r.panes) != 1 {
		t.Fatalf("len(r.panes) = %d, want 1", len(r.panes))
	}
	if _, ok := r.panes["p1"]; !ok {
		t.Fatal("pane p1 のエントリが作られていない")
	}
}

func TestDaemonRuntimeTick_DisappearedPaneEntryDropped(t *testing.T) {
	var panesNow []multiplexer.Pane
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
			return panesNow, nil
		},
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r, _ := newTestRuntime(t, client, now)
	cfgPath := missingConfigPath(t)

	panesNow = []multiplexer.Pane{claudePane("p1", multiplexer.AgentStatusIdle)}
	if _, _, err := r.tick(context.Background(), cfgPath, now); err != nil {
		t.Fatalf("1回目の tick() error = %v", err)
	}
	if len(r.panes) != 1 {
		t.Fatalf("1回目の tick 後 len(r.panes) = %d, want 1", len(r.panes))
	}

	panesNow = nil
	if _, _, err := r.tick(context.Background(), cfgPath, now.Add(time.Second)); err != nil {
		t.Fatalf("2回目の tick() error = %v", err)
	}
	if len(r.panes) != 0 {
		t.Fatalf("pane が消えた後も r.panes に残っている: %v (map が無制限に育ってしまう)", r.panes)
	}
}

func TestDaemonRuntimeTick_NonClaudePaneNeverGetsEntry(t *testing.T) {
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
			return []multiplexer.Pane{nonClaudePane("p1")}, nil
		},
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r, _ := newTestRuntime(t, client, now)

	if _, _, err := r.tick(context.Background(), missingConfigPath(t), now); err != nil {
		t.Fatalf("tick() error = %v", err)
	}
	if len(r.panes) != 0 {
		t.Errorf("non-Claude pane にエントリが作られた: %v", r.panes)
	}
	// PaneRead 等が呼ばれていれば、non-Claude pane を素通りできていない証拠になる。
	if len(client.Calls) != 1 || client.Calls[0] != "PaneList" {
		t.Errorf("client.Calls = %v, want [PaneList] のみ (non-Claude pane は読みに行かない)", client.Calls)
	}
}

// statusline の記録から session_id の引けない pane は、前景の pid で Claude Code の登録簿から補い、status.json に書く。
// 補えなければ空のまま書く。
func TestDaemonRuntimeTick_SessionIDFromRegistryPID(t *testing.T) {
	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	known := claudePane("pane-a", multiplexer.AgentStatusError)
	known.PID = 4242
	unknown := claudePane("pane-b", multiplexer.AgentStatusIdle)
	unknown.PID = 9999
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return []multiplexer.Pane{known, unknown}, nil },
	}
	r, statusPath := newTestRuntime(t, client, now)
	writeSessionRegistry(t, r, 4242, "session-a")

	if _, _, err := r.tick(context.Background(), missingConfigPath(t), now); err != nil {
		t.Fatalf("tick() error = %v", err)
	}

	snap, err := daemonstate.ReadStatusSnapshot(r.fs, statusPath)
	if err != nil || snap == nil || len(snap.Panes) != 2 {
		t.Fatalf("ReadStatusSnapshot() = %+v, %v", snap, err)
	}
	byPane := map[string]daemonstate.PaneStatus{}
	for _, p := range snap.Panes {
		byPane[p.PaneID] = p
	}
	if got := byPane["pane-a"]; got.SessionID != "session-a" {
		t.Errorf("pane-a の status = %+v, want session_id が補われる", got)
	}
	if got := byPane["pane-b"]; got.SessionID != "" {
		t.Errorf("pane-b の status = %+v, want session_id は空", got)
	}
}

// record の kind / msg は status.json に出す。
func TestDaemonRuntimeTick_RecordInStatus(t *testing.T) {
	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	pane := claudePaneWithSession("p1", "session-a", multiplexer.AgentStatusBlocked)
	pane.AgentKind = "permission"
	pane.AgentMessage = "approve Bash: rm -rf ./tmp/junk"
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return []multiplexer.Pane{pane}, nil },
	}
	r, statusPath := newTestRuntime(t, client, now)

	if _, _, err := r.tick(context.Background(), missingConfigPath(t), now); err != nil {
		t.Fatalf("tick() error = %v", err)
	}

	snap, err := daemonstate.ReadStatusSnapshot(r.fs, statusPath)
	if err != nil || snap == nil || len(snap.Panes) != 1 {
		t.Fatalf("ReadStatusSnapshot() = %+v, %v; want pane 1 件", snap, err)
	}
	if got := snap.Panes[0]; got.AgentKind != "permission" || got.AgentMessage != pane.AgentMessage {
		t.Errorf("status.json の record = kind %q, message %q; want permission, %q", got.AgentKind, got.AgentMessage, pane.AgentMessage)
	}
}

func TestDaemonRuntimeTick_IdleShutdown(t *testing.T) {
	var panesNow []multiplexer.Pane
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return panesNow, nil },
	}
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r, statusPath := newTestRuntime(t, client, t0)
	cfgPath := writeConfig(t, r, statusPath, `{"idleShutdownMinutes": 10}`)
	ctx := context.Background()

	// 1回目: Claude pane 0件 → idleSince が t0 にセットされる。
	panesNow = nil
	if shutdown, _, err := r.tick(ctx, cfgPath, t0); err != nil || shutdown {
		t.Fatalf("1回目の tick: shutdown=%v, err=%v, want false, nil", shutdown, err)
	}
	if !r.idleSince.Equal(t0) {
		t.Fatalf("1回目の tick 後 r.idleSince = %v, want %v", r.idleSince, t0)
	}

	// 2回目: 9分後、まだ閾値 (10分) 未満 → shutdown しない、idleSince は据え置き。
	t1 := t0.Add(9 * time.Minute)
	if shutdown, _, err := r.tick(ctx, cfgPath, t1); err != nil || shutdown {
		t.Fatalf("2回目の tick (閾値未満): shutdown=%v, err=%v, want false, nil", shutdown, err)
	}
	if !r.idleSince.Equal(t0) {
		t.Fatalf("2回目の tick 後 r.idleSince = %v, want %v (据え置きのはず)", r.idleSince, t0)
	}

	// 3回目: Claude pane が再出現 → idleSince がリセットされる (ゼロ値に戻る)。
	t2 := t1.Add(time.Second)
	panesNow = []multiplexer.Pane{claudePane("p1", multiplexer.AgentStatusIdle)}
	if shutdown, _, err := r.tick(ctx, cfgPath, t2); err != nil || shutdown {
		t.Fatalf("3回目の tick (pane再出現): shutdown=%v, err=%v, want false, nil", shutdown, err)
	}
	if !r.idleSince.IsZero() {
		t.Fatalf("pane 再出現後 r.idleSince = %v, want ゼロ値", r.idleSince)
	}

	// 4回目: 再び 0 件 → idleSince が t3 (新しい基準点) にセットされる。
	t3 := t2.Add(time.Second)
	panesNow = nil
	if shutdown, _, err := r.tick(ctx, cfgPath, t3); err != nil || shutdown {
		t.Fatalf("4回目の tick: shutdown=%v, err=%v, want false, nil", shutdown, err)
	}
	if !r.idleSince.Equal(t3) {
		t.Fatalf("4回目の tick 後 r.idleSince = %v, want %v (t0 ではなく t3 が新しい基準点)", r.idleSince, t3)
	}

	// 5回目: t3 から 10分1秒後 → 閾値に達し shutdown。
	t4 := t3.Add(10*time.Minute + time.Second)
	shutdown, cfg, err := r.tick(ctx, cfgPath, t4)
	if err != nil {
		t.Fatalf("5回目の tick() error = %v", err)
	}
	if !shutdown {
		t.Fatal("5回目の tick: shutdown = false, want true (アイドル閾値超過)")
	}
	if cfg.IdleShutdownMinutes != 10 {
		t.Errorf("cfg.IdleShutdownMinutes = %d, want 10 (設定ファイルが反映されていない)", cfg.IdleShutdownMinutes)
	}
}

func TestDaemonRuntimeTick_ConsecutiveFailures(t *testing.T) {
	sentinelErr := errors.New("rex に到達できない")
	cfgPath := missingConfigPath(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	t.Run("閾値まで連続失敗すると自己終了する", func(t *testing.T) {
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) { return nil, sentinelErr },
		}
		r, _ := newTestRuntime(t, client, now)

		for i := 1; i < maxConsecutiveTickFailures; i++ {
			shutdown, _, err := r.tick(ctx, cfgPath, now.Add(time.Duration(i)*time.Second))
			if shutdown {
				t.Fatalf("%d 回目の失敗で shutdown してしまった (閾値は %d 回)", i, maxConsecutiveTickFailures)
			}
			if !errors.Is(err, sentinelErr) {
				t.Fatalf("%d 回目の tick() error = %v, want sentinelErr を wrap", i, err)
			}
			if r.consecutiveFailures != i {
				t.Fatalf("%d 回目の tick 後 r.consecutiveFailures = %d, want %d", i, r.consecutiveFailures, i)
			}
		}

		shutdown, _, err := r.tick(ctx, cfgPath, now.Add(time.Duration(maxConsecutiveTickFailures)*time.Second))
		if !shutdown {
			t.Fatalf("%d 回目 (閾値) の tick で shutdown = false, want true", maxConsecutiveTickFailures)
		}
		if !errors.Is(err, sentinelErr) {
			t.Fatalf("%d 回目の tick() error = %v, want sentinelErr を wrap", maxConsecutiveTickFailures, err)
		}
	})

	t.Run("途中で成功するとカウンタがリセットされる", func(t *testing.T) {
		mode := "fail"
		client := &multiplexerfake.Client{
			PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
				if mode == "fail" {
					return nil, sentinelErr
				}
				return nil, nil
			},
		}
		r, _ := newTestRuntime(t, client, now)

		for i := 1; i <= 3; i++ {
			if _, _, err := r.tick(ctx, cfgPath, now.Add(time.Duration(i)*time.Second)); !errors.Is(err, sentinelErr) {
				t.Fatalf("準備の %d 回目の tick() error = %v, want sentinelErr", i, err)
			}
		}
		if r.consecutiveFailures != 3 {
			t.Fatalf("準備後 r.consecutiveFailures = %d, want 3", r.consecutiveFailures)
		}

		mode = "success"
		successAt := now.Add(4 * time.Second)
		if shutdown, _, err := r.tick(ctx, cfgPath, successAt); err != nil || shutdown {
			t.Fatalf("成功 tick: shutdown=%v, err=%v, want false, nil", shutdown, err)
		}
		if r.consecutiveFailures != 0 {
			t.Fatalf("成功後 r.consecutiveFailures = %d, want 0 (リセットされるはず)", r.consecutiveFailures)
		}

		// リセット後、閾値未満の失敗では shutdown しないことを確認する。
		mode = "fail"
		for i := 1; i < maxConsecutiveTickFailures; i++ {
			shutdown, _, err := r.tick(ctx, cfgPath, successAt.Add(time.Duration(i)*time.Second))
			if shutdown {
				t.Fatalf("リセット後 %d 回目の失敗で shutdown してしまった (カウンタが引き継がれている疑い)", i)
			}
			if !errors.Is(err, sentinelErr) {
				t.Fatalf("リセット後 %d 回目の tick() error = %v, want sentinelErr", i, err)
			}
		}

		// リセット後ちょうど閾値回目の失敗で shutdown する。
		shutdown, _, err := r.tick(ctx, cfgPath, successAt.Add(time.Duration(maxConsecutiveTickFailures)*time.Second))
		if !shutdown {
			t.Fatal("リセット後、閾値回目の失敗で shutdown = false, want true")
		}
		if !errors.Is(err, sentinelErr) {
			t.Fatalf("リセット後、閾値回目の tick() error = %v, want sentinelErr", err)
		}
	})
}

// claudePaneWithSession は SessionID (backend が sidecar から引いた値) まで埋めた Claude pane を作る。
// pane と Claude セッションの対応付けは SessionID だけが持つ。
func claudePaneWithSession(paneID, sessionID string, status multiplexer.AgentStatus) multiplexer.Pane {
	pane := claudePane(paneID, status)
	pane.SessionID = sessionID
	return pane
}
