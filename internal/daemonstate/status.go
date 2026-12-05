package daemonstate

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// PaneStatus は status.json に書き出す pane 1 枚分のスナップショット。
type PaneStatus struct {
	PaneID string `json:"pane_id"`
	// SessionID は pane で動いている Claude セッションの ID。紐づいていなければ省く。
	// 依存図 (deps) がタスクとセッションを突き合わせ、指示を送る宛先にする。
	SessionID   string `json:"session_id,omitempty"`
	CWD         string `json:"cwd"`
	AgentStatus string `json:"agent_status"`
	// AgentKind と AgentMessage は Claude Code の自己申告 (record の kind / msg)。無ければ省く。
	AgentKind     string     `json:"agent_kind,omitempty"`
	AgentMessage  string     `json:"agent_message,omitempty"`
	MonitorStatus string     `json:"monitor_status"`
	WaitUntil     *time.Time `json:"wait_until,omitempty"`
	Attempts      int        `json:"attempts"`
	LastOutcome   string     `json:"last_outcome"`
	// DetectReason は上限を判定できない理由 (session_id が引けない、transcript が読めない)。判定できていれば省く。
	// doctor がそのまま出す。
	DetectReason string    `json:"detect_reason,omitempty"`
	LastTickAt   time.Time `json:"last_tick_at"`
	// Rex は pane の居る rex の session と window。引けていなければ省く。依存図 (deps) がノードに写す。
	Rex *protocol.RexPlacement `json:"rex,omitempty"`
}

// StatusSnapshot は status.json (XDG state 配下、apppath.StatusFile) の内容。daemon が
// tick のたびに上書きし、`status` コマンドがこれを読んで表示する。
type StatusSnapshot struct {
	PID int `json:"pid"`
	// Backend は daemon が見ている多重化ツール (rex)。status / doctor が表示に使う。
	// 記録を始める前の daemon が書いたものでは空になる。
	Backend string `json:"backend,omitempty"`
	// RexPlacement は pane の置き場 (PaneStatus.Rex) を書く daemon が付ける印。印の無い status.json は置き場を書く前の
	// daemon が書いたもので、依存図は置き場の無いノードに daemon の更新を促す。
	RexPlacement bool         `json:"rex_placement,omitempty"`
	StartedAt    time.Time    `json:"started_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Panes        []PaneStatus `json:"panes"`
}

// WriteStatusSnapshot は fsys の path へ status.json を原子的に書き込む (statefile)。
// 人が cat して読む想定なので indent 付きで書く。
func WriteStatusSnapshot(fsys statefs.FS, path string, pid int, backend string, startedAt, now time.Time, panes []PaneStatus) error {
	snap := StatusSnapshot{PID: pid, Backend: backend, RexPlacement: true, StartedAt: startedAt, UpdatedAt: now, Panes: panes}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("status snapshot の JSON 化に失敗: %w", err)
	}
	return statefile.WriteFileAtomic(fsys, path, ".status.json.*", data)
}

// ReadStatusSnapshot は fsys の path から status.json を読む。ファイルが存在しない場合は
// (daemon が一度も tick していない、または起動していない) (nil, nil) を返す。
func ReadStatusSnapshot(fsys statefs.FS, path string) (*StatusSnapshot, error) {
	var snap StatusSnapshot
	found, err := statefile.ReadJSON(fsys, path, &snap)
	if err != nil || !found {
		return nil, err
	}
	return &snap, nil
}

// Running は動いている daemon の pid と、その daemon が書いた status.json を返す。daemon が動いていなければ pid は 0。
// status.json が無いか前の daemon が残したものなら snap は nil (snap.PID を pid と突き合わせる。突き合わせないと、
// 数秒前に起きた daemon の情報として古い pane の一覧や起動時刻を見せてしまう)。status / deps / adopt が同じ判断で読む。
// PID ファイルと status.json は fsys から読み、pid の生死はこのマシンの process で見る。
func Running(fsys statefs.FS, p apppath.Paths) (pid int, snap *StatusSnapshot, err error) {
	if pid, err = ReadPIDFile(fsys, p.PIDFile()); err != nil || !PIDAlive(pid) {
		return 0, nil, err
	}
	if snap, err = ReadStatusSnapshot(fsys, p.StatusFile()); err != nil {
		return 0, nil, err
	}
	if snap != nil && snap.PID != pid {
		snap = nil
	}
	return pid, snap, nil
}
