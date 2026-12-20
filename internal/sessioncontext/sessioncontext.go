// Package sessioncontext は context/<session_id>.json (statusline が観測した context 使用率、
// セッション名、Claude Code が動いている端末多重化ツールの場所) の書式を読み書き両方で持つ。
// 書くのは statusline の stdin を受ける sessionstate.IngestStatusline、読むのは
// block から session_id を逆引きする backend (rex へ渡す) と、ノードとメモにセッション名を付ける deps。
package sessioncontext

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Retention は context state を残す期間。依存図が終了したセッションの名前をここから引くので、その作業とタスクの記録
// (worklog.Retention、tasklog.Retention) が残る間は消さない。期間の関係は `daemon/retention_test.go` が確かめる。
// pane が見えている間は daemon が tick ごとに mtime を進める (Touch) ので、消えるのは閉じたセッションの記録だけ。
// 「この state がいつまで意味を持つか」は書式の知識なので、消す側
// (sessionstate.Prune) ではなくここに置く。
const Retention = 7 * 24 * time.Hour

// 端末多重化ツールの種類。context/<session_id>.json の multiplexer.kind に書く値。
const MultiplexerKindRex = "rex"

// Store は context/ の置き場所を持つ。ゼロ値の Store は Dir が空文字列で、
// 読み込みは「まだ何も無い」として振る舞う。
type Store struct {
	FS  statefs.FS
	Dir string
}

// New は XDG state ディレクトリ (apppath.Paths.StateDir) から置き場所を導出する。
func New(stateDir string) Store {
	return NewFS(statefs.OS(), stateDir)
}

// NewFS は fsys の上の stateDir から置き場所を導出する。
func NewFS(fsys statefs.FS, stateDir string) Store {
	return Store{FS: fsys, Dir: filepath.Join(stateDir, "context")}
}

// MultiplexerRef は Claude Code が動いている端末多重化ツールの場所 (rex の Block)。
type MultiplexerRef struct {
	Kind  string
	Block string
}

// id は kind の中で場所を指す ID (rex は block)。
func (r MultiplexerRef) id() string {
	return r.Block
}

// Record は context/<session_id>.json に書く 1 回の観測。
type Record struct {
	SessionID string
	// SessionName は statusline の stdin の session_name。無ければ空。
	SessionName    string
	UsedPercentage float64
	ObservedAt     time.Time
	// Multiplexer は端末多重化ツールの外なら nil。
	Multiplexer *MultiplexerRef
}

// contextFile は context/<session_id>.json の生の形。読むのは ListMultiplexerBlocks
// (block から session への逆引き) と ListSessionNames (依存図のノードとメモの名前) で、observed_at は
// 同じ block の記録が複数あるときに最新を選ぶのに使う。
type contextFile struct {
	SessionID      string  `json:"session_id"`
	SessionName    string  `json:"session_name,omitempty"`
	UsedPercentage float64 `json:"used_percentage"`
	ObservedAt     int64   `json:"observed_at"`
	// Multiplexer は ListMultiplexerBlocks が block から session を逆引きするのに使う。
	Multiplexer *multiplexerFile `json:"multiplexer,omitempty"`
}

// multiplexerFile は context/<session_id>.json の multiplexer の生の形。
type multiplexerFile struct {
	Kind  string `json:"kind"`
	Block string `json:"block,omitempty"`
}

func newMultiplexerFile(ref *MultiplexerRef) *multiplexerFile {
	if ref == nil {
		return nil
	}
	return &multiplexerFile{Kind: ref.Kind, Block: ref.Block}
}

func (m *multiplexerFile) ref() MultiplexerRef {
	return MultiplexerRef{Kind: m.Kind, Block: m.Block}
}

// Write は rec を context/<session_id>.json へ書く。
// 書き込みは同一ディレクトリの一時ファイル経由の rename で原子的に行う (statefile)。
func (s Store) Write(rec Record) error {
	path, err := statefile.SessionPath(s.Dir, rec.SessionID, ".json")
	if err != nil {
		return err
	}
	if path == "" {
		return errors.New("context の書き込みに session ID が無い")
	}
	return statefile.WriteJSONAtomic(s.FS, path, ".context.*", contextFile{
		SessionID:      rec.SessionID,
		SessionName:    rec.SessionName,
		UsedPercentage: rec.UsedPercentage,
		ObservedAt:     rec.ObservedAt.Unix(),
		Multiplexer:    newMultiplexerFile(rec.Multiplexer),
	})
}

// Touch は sessionIDs の記録の mtime を now に進める。pane が見えている (生きている) セッションの記録を、statusline の
// 描画が止まったまま (idle のまま) 保持期間で消さないため。記録の無いセッションは何もしない。最新の記録の選び方は
// observed_at で、mtime を進めても変わらない。
func (s Store) Touch(sessionIDs []string, now time.Time) error {
	if s.Dir == "" {
		return nil
	}
	var errs []error
	for _, id := range sessionIDs {
		path, err := statefile.SessionPath(s.Dir, id, ".json")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if path == "" {
			continue
		}
		if err := s.FS.Chtimes(path, now, now); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ListMultiplexerBlocks は context/ を 1 回走査し、kind の block の ID から session_id への対応を返す。
// block と session の対応はこの記録 (statusline が書く) だけから引く。
//
// 同じ ID の記録が複数あれば observed_at が最新のもの (同値なら名前順で先) を採る。
// 同じ block で Claude Code を起動し直すと、古い session の記録が prune まで残るため。
// 壊れたファイルは読み飛ばす。ディレクトリが無い・ゼロ値の Store なら空を返す。
func (s Store) ListMultiplexerBlocks(kind string) (map[string]string, error) {
	files, err := s.readAll()
	if err != nil {
		return nil, err
	}
	sessions := map[string]string{}
	observed := map[string]int64{}
	for _, raw := range files {
		if raw.Multiplexer == nil || raw.Multiplexer.Kind != kind {
			continue
		}
		id := raw.Multiplexer.ref().id()
		if id == "" {
			continue
		}
		if prev, seen := observed[id]; seen && raw.ObservedAt <= prev {
			continue
		}
		sessions[id] = raw.SessionID
		observed[id] = raw.ObservedAt
	}
	return sessions, nil
}

// ListSessionNames は context/ を 1 回走査し、session_id からセッション名への対応を返す。
// 名前の無い記録は載せない。記録は prune (Retention) まで残るので、終了したセッションの名前も引ける。
func (s Store) ListSessionNames() (map[string]string, error) {
	files, err := s.readAll()
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, raw := range files {
		if raw.SessionName != "" {
			names[raw.SessionID] = raw.SessionName
		}
	}
	return names, nil
}

// readAll は context/ 直下の記録を読む。壊れたファイルと session_id の無い記録は読み飛ばす。
// ディレクトリが無い・ゼロ値の Store なら空を返す。
func (s Store) readAll() ([]contextFile, error) {
	if s.Dir == "" {
		return nil, nil
	}
	entries, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("context ディレクトリの走査に失敗: %w", err)
	}
	var files []contextFile
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if raw, ok := readContextFile(s.FS, filepath.Join(s.Dir, entry.Name())); ok && raw.SessionID != "" {
			files = append(files, raw)
		}
	}
	return files, nil
}

// readContextFile は context file を読む。読めない・壊れているなら false。
func readContextFile(fsys statefs.FS, path string) (contextFile, bool) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return contextFile{}, false
	}
	var raw contextFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return contextFile{}, false
	}
	return raw, true
}
