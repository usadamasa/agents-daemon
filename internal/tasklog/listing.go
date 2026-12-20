package tasklog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// listingExt は TaskList の一覧の目印 (<tool_use_id>.listing) の拡張子。
const listingExt = ".listing"

// listing は TaskList の一覧の目印の中身。読み書きはセッションのロックの中で行う。
type listing struct {
	// Touched は、目印を置いた後に TaskUpdate の hook が記録を書いたタスク。
	Touched []string `json:"touched"`
	// Created は、目印を置いた後に TaskCreate の hook が記録を書いたタスク。一覧に無ければ、一覧の後に作られたかもしれない。
	Created []string `json:"created"`
}

// startListing は TaskList の PreToolUse hook で目印を置く。tool はこの hook が済んでから一覧を取るので、一覧より後の
// TaskUpdate の hook は必ず目印の後に書く。一覧を取らずに終わった目印は Prune が Retention で消す。
// cc-premise: 2.1.353 hooks PreToolUse の hook が済んでから tool が動き、PostToolUse と同じ tool_use_id を持つ (2026-12-21 に実測)
func (w *writer) startListing() error {
	path, err := w.listingPath()
	if err != nil {
		return err
	}
	return statefile.WriteJSONAtomic(w.fs, path, ".listing.*", listing{Touched: []string{}, Created: []string{}})
}

// touchListings は置いてある目印の全部に、記録を書いたタスクの ID を足す。created は TaskCreate の hook か。
func (w *writer) touchListings(id string, created bool) error {
	entries, err := afero.ReadDir(w.fs, w.dir)
	if err != nil {
		return fmt.Errorf("一覧の目印を探せない: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != listingExt {
			continue
		}
		path := filepath.Join(w.dir, e.Name())
		var l listing
		if _, err := statefile.ReadJSON(w.fs, path, &l); err != nil {
			continue // 読めない目印は sync も使わない。
		}
		ids := &l.Touched
		if created {
			ids = &l.Created
		}
		if slices.Contains(*ids, id) {
			continue
		}
		*ids = append(*ids, id)
		errs = append(errs, statefile.WriteJSONAtomic(w.fs, path, ".listing.*", l))
	}
	return errors.Join(errs...)
}

// sinceListing は、この TaskList の目印の中身を返す。目印が無い (PreToolUse の hook が落ちた) か読めなければ ok は false。
func (w *writer) sinceListing() (l listing, ok bool) {
	path, err := w.listingPath()
	if err != nil {
		return listing{}, false
	}
	found, err := statefile.ReadJSON(w.fs, path, &l)
	if err != nil || !found {
		return listing{}, false
	}
	return l, true
}

// endListing は同期し終えた TaskList の目印を消す。
func (w *writer) endListing() error {
	path, err := w.listingPath()
	if err != nil {
		return nil // 目印を置けない入力には、消す目印も無い。
	}
	if err := w.fs.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("一覧の目印を消せない: %w", err)
	}
	return nil
}

func (w *writer) listingPath() (string, error) {
	if !statefile.ValidSessionID(w.in.ToolUseID) {
		return "", fmt.Errorf("tool_use_id %q はファイル名に使えない", w.in.ToolUseID)
	}
	return filepath.Join(w.dir, w.in.ToolUseID+listingExt), nil
}
