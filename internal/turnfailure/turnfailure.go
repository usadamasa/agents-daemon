// Package turnfailure は turn-failures/<session_id>.json (StopFailure hook が受けた、turn を終わらせた API error)
// の書式を読み書き両方で持つ。書き、消すのは `agents-daemon ingest-turn-failure`、読むのは daemon。
//
// 上限の判定は transcript の末尾の entry で行い、この記録は突き合わせに使う。記録が rate_limit なのに transcript が
// 上限と読めなければ transcript の形が変わった疑いで、daemon が daemon.log に残す。上限の出来事の記録 (limit-events) にも添える。
// hook が走らないセッションでは記録が無く、判定はそれだけで成り立つ。
package turnfailure

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Retention は記録を残す期間。ふつうは次の turn で消えるので、これが消すのは閉じたセッションの残りだけ。
// pane が見えている間は daemon が tick ごとに mtime を進める (Touch) ので、週の上限の解除を何日待っても消えない。
const Retention = 24 * time.Hour

// Store は turn-failures/ の置き場所を持つ。ゼロ値は書かず、読みは「無い」、消さない。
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
	return Store{FS: fsys, Dir: filepath.Join(stateDir, "turn-failures")}
}

// Record はセッションの最後の StopFailure。欄の名前は hook の入力に揃える。
type Record struct {
	SessionID string `json:"session_id"`
	// Error は Claude Code が API error を分類した語 (rate_limit、overloaded、server_error など)。
	Error        string `json:"error"`
	ErrorDetails string `json:"error_details,omitempty"`
	// Message は会話に描いたエラーの文 (`API Error: …`、上限なら `You've hit your …`)。
	Message    string    `json:"last_assistant_message,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}

// hookInput は StopFailure hook の stdin のうち、記録に要る部分。
// cc-premise: 2.1.316 hooks StopFailure の入力の欄 (error、error_details、last_assistant_message)
type hookInput struct {
	SessionID     string `json:"session_id"`
	HookEventName string `json:"hook_event_name"`
	Error         string `json:"error"`
	ErrorDetails  string `json:"error_details"`
	Message       string `json:"last_assistant_message"`
}

// unknownError は error が無い入力に付ける語。Claude Code 自身も分類できない error をこの語で渡す。
const unknownError = "unknown"

// Ingest は hook の入力からセッションの記録を更新する。StopFailure で上書きし、Stop (turn が成功で終わった) と
// UserPromptSubmit (次の turn が始まった) で消す。記録が残るのは「最後の turn が API error で終わり、
// 次の turn がまだ始まっていない」間だけになり、上限の出来事に無関係な古い失敗が添えられない。
// Stop だけでは利用者が Esc で止めた turn (Stop が走らない) の後に古い失敗が残る。session_id が無ければ何もしない。
//
// cc-premise: 2.1.316 hooks StopFailure は Stop の代わりに走り、Stop は API error の turn では走らない
func (s Store) Ingest(input []byte, now time.Time) error {
	var in hookInput
	if err := json.Unmarshal(input, &in); err != nil {
		return fmt.Errorf("hook の入力のパースに失敗: %w", err)
	}
	switch in.HookEventName {
	case "StopFailure", "Stop", "UserPromptSubmit":
	default:
		return fmt.Errorf("扱わない hook の入力 (%q)", in.HookEventName)
	}
	path, err := s.file(in.SessionID)
	if err != nil || path == "" {
		return err
	}
	if in.HookEventName != "StopFailure" {
		if err := s.FS.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s の削除に失敗: %w", path, err)
		}
		return nil
	}
	if in.Error == "" {
		in.Error = unknownError
	}
	return statefile.WriteJSONAtomic(s.FS, path, ".turn-failures.*", Record{
		SessionID:    in.SessionID,
		Error:        in.Error,
		ErrorDetails: in.ErrorDetails,
		Message:      in.Message,
		ObservedAt:   now,
	})
}

// Load は sessionID の記録を読む。sessionID が空か、記録が無ければ (nil, nil)。
func (s Store) Load(sessionID string) (*Record, error) {
	path, err := s.file(sessionID)
	if err != nil || path == "" {
		return nil, err
	}
	var rec Record
	ok, err := statefile.ReadJSON(s.FS, path, &rec)
	if err != nil || !ok {
		return nil, err
	}
	return &rec, nil
}

// Touch は sessionIDs の記録の mtime を now に進める。上限で止まったまま待っている生きているセッションの記録を、
// 待機が明ける前に保持期間で消さないため (記録は次の turn で消えるので、残すのは止まっている間だけになる)。
// 記録の無いセッションは何もしない。observed_at は変えない。
func (s Store) Touch(sessionIDs []string, now time.Time) error {
	if s.Dir == "" {
		return nil
	}
	var errs []error
	for _, id := range sessionIDs {
		path, err := s.file(id)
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

// Prune は mtime が Retention より古い記録を消し、消した数を返す。ディレクトリが無ければ何もしない。
func (s Store) Prune(now time.Time) (int, error) {
	return statefile.PruneDir(s.FS, s.Dir, now.Add(-Retention))
}

// file は sessionID の記録のパス。ゼロ値の Store と空の sessionID は ("", nil) で、呼び出し元は何もしない。
func (s Store) file(sessionID string) (string, error) {
	if s.Dir == "" {
		return "", nil
	}
	return statefile.SessionPath(s.Dir, sessionID, ".json")
}
