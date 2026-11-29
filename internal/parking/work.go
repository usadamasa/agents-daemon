package parking

import (
	"fmt"
	"time"

	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// Works はセッションの作業の記録 (worklog.Store が満たす)。タスクの無いセッションの作業をメモへ移すときに触る。
type Works interface {
	Get(sessionID string) (worklog.Record, bool)
	RemoveIfUnchanged(sessionID string, seen worklog.Record, before func() error) (bool, error)
}

// AdoptWork は終了したセッションの作業 (タスクの無いセッションの記録、#368) を、Adopt と同じ出自 adopted、種類 scope の
// メモにし、作業の記録を消す。題は見せる題 (人が直した題、推定の題、最初の prompt の順)、detail は最後のターンの要約。
// exited に渡す時刻は作業の記録の updated_at (Stop ごとに進む)。確かめられなければメモを書かず記録も消さない
// (models/handoff の LiveTaskKept と同じ門)。メモの repo は記録の repo の鍵で、worktree が消えていても本来の repo に
// なる (models/prlink の MemoRepo)。鍵の無い記録は移さない。
func (s Store) AdoptWork(sessionID string, works Works, exited func(sessionID string, after time.Time) error, now time.Time) (Added, error) {
	w, ok := works.Get(sessionID)
	if !ok {
		return Added{}, fmt.Errorf("セッション %s の作業の記録が無い", sessionID)
	}
	title := worklog.Title(w)
	if title == "" {
		return Added{}, fmt.Errorf("セッション %s の作業に題が無い (prompt を打っていない)", sessionID)
	}
	if w.Repo == "" {
		return Added{}, fmt.Errorf("セッション %s の作業の記録に repo の鍵が無い", sessionID)
	}
	if err := exited(sessionID, w.UpdatedAt); err != nil {
		return Added{}, fmt.Errorf("セッション %s の作業は移さない: %w", sessionID, err)
	}
	e := Entry{Kind: KindScope, Title: title, Detail: w.Summary, DefaultTaken: AdoptedDefault}
	// 記録の lock の中で、確認のときから変わっていなければメモを書いてから消す (Adopt と同じ)。書き換わっていれば
	// メモを書かず記録も消さずにゼロ値の Added を返す。
	var added Added
	_, err := works.RemoveIfUnchanged(sessionID, w, func() error {
		var err error
		added, err = s.add(w.Repo, e, OriginAdopted, Source{SessionID: sessionID, CWD: w.CWD, At: now})
		return err
	})
	return added, err
}
