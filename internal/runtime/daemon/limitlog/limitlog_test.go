package limitlog

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func memStore() Store {
	return NewFS(statefsmem.New(), "/state")
}

func readFile(t *testing.T, s Store, path string) ([]byte, error) {
	t.Helper()
	f, err := s.FS.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

func writeFile(t *testing.T, s Store, path, content string) {
	t.Helper()
	f, err := s.FS.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAppend(t *testing.T) {
	s := memStore()
	at := time.Date(2026, 10, 20, 23, 5, 0, 0, time.FixedZone("JST", 9*3600))
	ev := Event{
		At:        at,
		PaneID:    "block:1",
		SessionID: "sid-1",
		CWD:       "/w",
		Outcome:   "waiting",
		Kind:      "limit",
		Attempts:  0,
		Record:    Record{AgentStatus: "working", Msg: "長い作業"},
		Geometry:  &multiplexer.Geometry{Rows: 11, Columns: 139, AlternateScreen: true},
		Settings:  Settings{ReadLines: 25, DetectionTailLines: 15},
		Screen:    "line 1\nline 2\n",
		Hint:      "none",
		Transcript: &Transcript{
			Path: "/home/x/.claude/projects/-w/sid-1.jsonl", UUID: "u1", Type: "assistant", Timestamp: at.Add(-time.Minute),
			Version: "2.1.319", Error: "rate_limit", APIErrorStatus: 429, Text: "You've hit your session limit",
			Quota: &Quota{Status: "rejected", RateLimitType: "five_hour", ResetsAt: new(at.Add(time.Hour))},
		},
	}
	if err := s.Append(ev); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	ev.Outcome = "retried"
	ev.Attempts = 1
	if err := s.Append(ev); err != nil {
		t.Fatalf("Append() 2 回目 error = %v", err)
	}
	ev.At = at.Add(24 * time.Hour)
	if err := s.Append(ev); err != nil {
		t.Fatalf("Append() 翌日 error = %v", err)
	}

	// 1 出来事 1 行で、日付ごとのファイルに入る。
	data, err := readFile(t, s, filepath.Join(s.Dir, "2026-10-20.jsonl"))
	if err != nil {
		t.Fatalf("当日のファイルが無い: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("行数 = %d, want 2:\n%s", len(lines), data)
	}
	var got Event
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("1 行目を JSON として読めない: %v", err)
	}
	if got.Outcome != "waiting" || got.Kind != "limit" || got.Screen != "line 1\nline 2\n" || got.Geometry == nil || got.Geometry.Rows != 11 {
		t.Errorf("読み戻した Event = %+v", got)
	}
	if got.Transcript == nil || got.Transcript.UUID != "u1" || got.Transcript.Quota == nil || !got.Transcript.Quota.ResetsAt.Equal(at.Add(time.Hour)) {
		t.Errorf("transcript が往復していない: %+v", got.Transcript)
	}
	if !strings.Contains(lines[0], `"quota_limits":{"status":"rejected","rate_limit_type":"five_hour"`) {
		t.Errorf("quota_limits の欄の名前が違う: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"attempts":1`) {
		t.Errorf("2 行目に attempts が無い: %s", lines[1])
	}
	if _, err := s.FS.Stat(filepath.Join(s.Dir, "2026-10-21.jsonl")); err != nil {
		t.Errorf("翌日のファイルが無い: %v", err)
	}
	// 無いものは書かない (後から読む人が「欄が無い = 取れなかった」と読めるように)。
	if strings.Contains(lines[0], `"turn_failure"`) || strings.Contains(lines[0], `"geometry_error"`) || strings.Contains(lines[0], `"reason"`) {
		t.Errorf("無い欄が出ている: %s", lines[0])
	}
	// 検知の tick (画面を読んでいない) では screen と hint も出ない。
	quiet := Event{At: at, Outcome: "no-session", Kind: "none", Reason: "pane に session_id が無い"}
	if err := s.Append(quiet); err != nil {
		t.Fatal(err)
	}
	data, err = readFile(t, s, filepath.Join(s.Dir, "2026-10-20.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	last := strings.Split(strings.TrimRight(string(data), "\n"), "\n")[2]
	if strings.Contains(last, `"screen"`) || strings.Contains(last, `"hint"`) || strings.Contains(last, `"transcript"`) || !strings.Contains(last, `"reason"`) {
		t.Errorf("判定できなかった出来事の欄: %s", last)
	}
}

// ゼロ値の Store は書かない (daemon のテストが置き場を用意せずに tick を回せるようにするため)。
func TestAppend_ZeroStore(t *testing.T) {
	if err := (Store{}).Append(Event{At: time.Now()}); err != nil {
		t.Fatalf("ゼロ値の Store の Append() error = %v", err)
	}
}

func TestPrune(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	s := memStore()
	if err := s.Append(Event{At: now}); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(s.Dir, "2026-09-01.jsonl")
	writeFile(t, s, old, "{}\n")
	mtime := now.Add(-Retention - time.Hour)
	if err := s.FS.Chtimes(old, mtime, mtime); err != nil {
		t.Fatal(err)
	}

	removed, err := s.Prune(now)
	if err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1", removed, err)
	}
	if _, err := s.FS.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("保持期間を過ぎたファイルが残っている (err=%v)", err)
	}
	if _, err := s.FS.Stat(filepath.Join(s.Dir, "2026-10-20.jsonl")); err != nil {
		t.Errorf("当日のファイルが消えた: %v", err)
	}

	// ディレクトリが無い、ゼロ値の Store は何もしない。
	if n, err := NewFS(statefsmem.New(), "/none").Prune(now); err != nil || n != 0 {
		t.Errorf("無いディレクトリの Prune() = %d, %v", n, err)
	}
	if n, err := (Store{}).Prune(now); err != nil || n != 0 {
		t.Errorf("ゼロ値の Prune() = %d, %v", n, err)
	}
}
