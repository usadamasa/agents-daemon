// Package claudesessions は Claude Code のセッションの登録簿 ($CLAUDE_CONFIG_DIR/sessions/<pid>.json) を読む。
// 動いているセッションごとに Claude Code が書くファイルで、ListAgents と SendMessage が宛先に使う名前と、
// process の pid を持つ。statusline の session_name は会話の題で、名前を付けずに起動したセッションではこの名前と
// 一致しない。書くのは Claude Code で、daemon は読むだけ。
//
// cc-premise: 2.1.316 peer-messaging sessions/<pid>.json の sessionId と name が ListAgents の名前の対 (nameSource は derived か user)
// cc-premise: 2.1.319 peer-messaging sessions/<pid>.json の pid は claude の process の pid (rex の foreground の pid と一致するのを実測)
package claudesessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Store は登録簿の置き場所を持つ。ゼロ値は Dir が空で、読み込みは空になる。
type Store struct {
	FS  statefs.FS
	Dir string
	// Alive は process の生存の確かめ。nil なら processAlive。テストが差し替える。
	Alive func(pid int) bool
	// StartedAt は process の起動時刻。読めなければ ok が false。nil なら daemonstate.ProcessStartTime。テストが差し替える。
	StartedAt func(pid int) (time.Time, bool)
}

// New は Claude Code の設定ディレクトリ (apppath.ClaudeConfigDir) から置き場所を導出する。
func New(configDir string) Store {
	return NewFS(statefs.OS(), configDir)
}

// NewFS は fsys の上の configDir から置き場所を導出する。
func NewFS(fsys statefs.FS, configDir string) Store {
	return Store{FS: fsys, Dir: filepath.Join(configDir, "sessions")}
}

// Session は登録簿の 1 ファイルのうち読む欄。
type Session struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
}

// Find は sessionID のセッションのうち process が生きているものを返す。無ければ ok=false。
// 同じ session ID のファイルが複数残っていても (pid を変えて resume した)、生きているものだけを見る。
func (s Store) Find(sessionID string) (Session, bool, error) {
	entries, err := s.readAll()
	if err != nil {
		return Session{}, false, err
	}
	for _, x := range entries {
		if x.SessionID == sessionID && s.alive(x.PID) {
			return x.Session, true, nil
		}
	}
	return Session{}, false, nil
}

// alive は pid の process が居るか。Alive が nil なら processAlive。
func (s Store) alive(pid int) bool {
	if s.Alive != nil {
		return s.Alive(pid)
	}
	return processAlive(pid)
}

// processAlive は pid の process が居るかを signal 0 で確かめる。権限が無い (EPERM) のは居るとみなす。
// pid が使い回されていれば別の process を居ると読むが、登録簿の session ID と組で引くので害は小さい。
// sandbox の中では EPERM になり全部を居ると読むので、daemon のバイナリは sandbox の外で打つ。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Names は session ID → ListAgents の名前を返す。名前か session ID の無いものは載せない。
// 終了したセッションのファイルが残っていても、引くのは見えている pane の session ID だけなので害は無い。
func (s Store) Names() (map[string]string, error) {
	entries, err := s.readAll()
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, x := range entries {
		if x.SessionID != "" && x.Name != "" {
			names[x.SessionID] = x.Name
		}
	}
	return names, nil
}

// SessionIDs は process の pid → session ID を返す。pid か session ID の無いものは載せない。
// doctor が、statusline の記録 (context/) から session の引けない pane の session を rex の foreground の pid で引くのに使う。
// 同じ pid で前に動いて落ちた process のファイルは載せない (見分け方は leftover)。
func (s Store) SessionIDs() (map[int]string, error) {
	files, err := s.byPID()
	if err != nil {
		return nil, err
	}
	ids := map[int]string{}
	for pid, f := range files {
		if !s.leftover(pid, f) {
			ids[pid] = f.sessionID
		}
	}
	return ids, nil
}

// Fill は SessionID の無い Claude の pane に、前景の pid で登録簿から session ID を補う (無ければそのまま)。
// 登録簿を読むのは補う pane があるときだけ (tick ごとに sessions/ を走査しない)。
// 同じ pid で前に動いて落ちた process のファイルからは補わない (見分け方は leftover)。
func (s Store) Fill(panes []multiplexer.Pane) error {
	var files map[int]registryFile
	for i := range panes {
		pane := &panes[i]
		if pane.SessionID != "" || pane.PID == 0 || !multiplexer.IsClaudeAgent(*pane) {
			continue
		}
		if files == nil {
			var err error
			if files, err = s.byPID(); err != nil {
				return err
			}
		}
		f, ok := files[pane.PID]
		if !ok || s.leftover(pane.PID, f) {
			continue
		}
		pane.SessionID = f.sessionID
	}
	return nil
}

// leftover は、登録簿のファイル f が pid の今の process のものでないかを返す。
// ファイルがその pid の process の起動より前に書かれていれば、同じ pid で前に動いて落ちた process のもの。
// 起動時刻を読めなければ (process が居ない、OS が答えない) 見分けられないので、今の process のものとして扱う。
func (s Store) leftover(pid int, f registryFile) bool {
	started, known := s.startedAt(pid)
	return known && f.modTime.Before(started)
}

// registryFile は登録簿の 1 ファイルの session ID と書かれた時刻。
type registryFile struct {
	sessionID string
	modTime   time.Time
}

// byPID は pid → その pid の登録簿のファイルを返す。pid か session ID の無いものは載せない。
func (s Store) byPID() (map[int]registryFile, error) {
	entries, err := s.readAll()
	if err != nil {
		return nil, err
	}
	files := map[int]registryFile{}
	for _, x := range entries {
		if x.PID != 0 && x.SessionID != "" {
			files[x.PID] = registryFile{sessionID: x.SessionID, modTime: x.modTime}
		}
	}
	return files, nil
}

// startedAt は pid の process の起動時刻。StartedAt が nil なら daemonstate.ProcessStartTime。
func (s Store) startedAt(pid int) (time.Time, bool) {
	if s.StartedAt != nil {
		return s.StartedAt(pid)
	}
	return daemonstate.ProcessStartTime(pid)
}

// fileEntry は登録簿の 1 ファイルの中身と、ファイルの mtime。
type fileEntry struct {
	Session
	modTime time.Time
}

// readAll は登録簿の .json を全部読む。壊れたものは読み飛ばす。ディレクトリが無い・ゼロ値の Store なら空。
func (s Store) readAll() ([]fileEntry, error) {
	if s.Dir == "" {
		return nil, nil
	}
	files, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("セッションの登録簿 (%s) の走査に失敗: %w", s.Dir, err)
	}
	var entries []fileEntry
	for _, e := range files {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(s.Dir, e.Name())
		// mtime は中身より先に読む。間で書き直されると古い mtime と新しい中身の組になり、補うのが 1 tick 遅れるだけで済む。
		info, err := s.FS.Stat(path)
		if err != nil {
			continue
		}
		data, err := afero.ReadFile(s.FS, path)
		if err != nil {
			continue
		}
		var x Session
		if json.Unmarshal(data, &x) != nil {
			continue
		}
		entries = append(entries, fileEntry{Session: x, modTime: info.ModTime()})
	}
	return entries, nil
}
