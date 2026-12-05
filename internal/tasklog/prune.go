package tasklog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Prune は保持期間を過ぎた記録を mtime で消し、空になったセッションのディレクトリも消す。消した
// ファイルの数を返す。完了したタスクは CompletedRetention、それ以外のタスクと TodoWrite のリスト、
// 消し損ねた一時ファイルは Retention で消す。keepCompleted が true を返すセッションの完了タスクは消さない。
// endpoint が true を返す完了タスク (依存の辺の端点) は CompletedRetention では消さず、Retention で消す。
// どちらも nil は何も残さない。消したタスクの墓標は Retention で消す。
// tasks/ のディレクトリを排他でロックし、hook がディレクトリを作ってから書き終えるまでの間には消さない
// (models/handoff の TaskDirLock)。
func (s Store) Prune(now time.Time, keepCompleted func(sessionID string) bool, endpoint func(sessionID, taskID string) bool) (int, error) {
	if s.Dir == "" {
		return 0, nil
	}
	if _, err := s.FS.Stat(s.Dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	held, err := s.FS.Lock(s.Dir, statefs.Exclusive)
	if err != nil {
		return 0, fmt.Errorf("tasks のロックを取れない: %w", err)
	}
	defer func() { _ = held.Unlock() }()
	sessions, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	for _, session := range sessions {
		if !session.IsDir() {
			continue
		}
		sessionID := session.Name()
		keep := keepCompleted != nil && keepCompleted(sessionID)
		isEndpoint := func(taskID string) bool { return endpoint != nil && endpoint(sessionID, taskID) }
		n, err := pruneSession(s.FS, filepath.Join(s.Dir, sessionID), now, keep, isEndpoint)
		removed += n
		if err != nil {
			errs = append(errs, err)
		}
	}
	return removed, errors.Join(errs...)
}

// Touch は生きているセッションの未完了のタスクと TodoWrite のリストの mtime を now に進める。中身は変えない。完了したタスクは
// 進めず、CompletedRetention で消えるままにする。ファイル名に使えない ID は飛ばして残りを進め、エラーにまとめて返す。
func (s Store) Touch(sessionIDs []string, now time.Time) error {
	if s.Dir == "" {
		return nil
	}
	var errs []error
	for _, id := range sessionIDs {
		if !validSession(id) {
			errs = append(errs, fmt.Errorf("session ID %q はファイル名に使えない", id))
			continue
		}
		dir := filepath.Join(s.Dir, id)
		paths := []string{filepath.Join(dir, todosFile)}
		for _, name := range taskFiles(s.FS, dir) {
			if t, ok := readTask(s.FS, filepath.Join(dir, name)); ok && t.Status != "completed" {
				paths = append(paths, filepath.Join(dir, name))
			}
		}
		for _, path := range paths {
			if err := s.FS.Chtimes(path, now, now); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// pruneSession はセッション 1 つぶんのディレクトリを掃除する。
func pruneSession(fsys statefs.FS, dir string, now time.Time, keepCompleted bool, endpoint func(taskID string) bool) (int, error) {
	entries, err := afero.ReadDir(fsys, dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	for _, info := range entries {
		if info.IsDir() {
			continue
		}
		path := filepath.Join(dir, info.Name())
		if !expired(fsys, path, info.Name(), now.Sub(info.ModTime()), keepCompleted, endpoint) {
			continue
		}
		if err := fsys.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	// 空なら消す。tasks/ を排他でロックしているので、このディレクトリに書きかけの hook は居ない。
	// 中身が残っていれば Remove は失敗するので、その失敗は無視する。
	_ = fsys.Remove(dir)
	return removed, errors.Join(errs...)
}

// expired は age 経ったファイルが保持期間を過ぎたかを返す。辺の端点の完了タスクは、未完了のタスクと同じ Retention で消す
// (上限を置かないと、生きている相手が辺の mtime を進め続ける間、作業の記録より長く残る。models/card の LivePlace)。
func expired(fsys statefs.FS, path, name string, age time.Duration, keepCompleted bool, endpoint func(taskID string) bool) bool {
	id, completed := completedTask(fsys, path, name)
	switch {
	case !completed:
		return age >= Retention
	case keepCompleted:
		return false
	case endpoint(id):
		return age >= Retention
	default:
		return age >= CompletedRetention
	}
}

// completedTask は name が完了したタスクの記録なら、その ID を返す。
func completedTask(fsys statefs.FS, path, name string) (string, bool) {
	if name == todosFile || filepath.Ext(name) != ".json" || name[0] == '.' {
		return "", false
	}
	t, ok := readTask(fsys, path)
	return t.ID, ok && t.Status == "completed"
}
