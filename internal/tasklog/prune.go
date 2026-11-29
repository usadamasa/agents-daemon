package tasklog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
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
	if _, err := os.Stat(s.Dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	unlock, err := flock(s.Dir, syscall.LOCK_EX)
	if err != nil {
		return 0, err
	}
	defer unlock()
	sessions, err := os.ReadDir(s.Dir)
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
		n, err := pruneSession(filepath.Join(s.Dir, sessionID), now, keep, isEndpoint)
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
		for _, name := range taskFiles(dir) {
			if t, ok := readTask(filepath.Join(dir, name)); ok && t.Status != "completed" {
				paths = append(paths, filepath.Join(dir, name))
			}
		}
		for _, path := range paths {
			if err := os.Chtimes(path, now, now); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// pruneSession はセッション 1 つぶんのディレクトリを掃除する。
func pruneSession(dir string, now time.Time, keepCompleted bool, endpoint func(taskID string) bool) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if !expired(path, e.Name(), now.Sub(info.ModTime()), keepCompleted, endpoint) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	// 空なら消す。tasks/ を排他でロックしているので、このディレクトリに書きかけの hook は居ない。
	// 中身が残っていれば Remove は失敗するので、その失敗は無視する。
	_ = os.Remove(dir)
	return removed, errors.Join(errs...)
}

// expired は age 経ったファイルが保持期間を過ぎたかを返す。辺の端点の完了タスクは、未完了のタスクと同じ Retention で消す
// (上限を置かないと、生きている相手が辺の mtime を進め続ける間、作業の記録より長く残る。models/card の LivePlace)。
func expired(path, name string, age time.Duration, keepCompleted bool, endpoint func(taskID string) bool) bool {
	id, completed := completedTask(path, name)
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
func completedTask(path, name string) (string, bool) {
	if name == todosFile || filepath.Ext(name) != ".json" || name[0] == '.' {
		return "", false
	}
	t, ok := readTask(path)
	return t.ID, ok && t.Status == "completed"
}
