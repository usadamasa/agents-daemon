package tasklog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

// ListTodos は全セッションの TodoWrite のリストを返す。壊れたファイルは読み飛ばす。
func (s Store) ListTodos() ([]record.TodoList, error) {
	if s.Dir == "" {
		return nil, nil
	}
	sessions, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("tasks の走査に失敗: %w", err)
	}
	var lists []record.TodoList
	for _, session := range sessions {
		if !session.IsDir() {
			continue
		}
		if list := readTodos(s.FS, filepath.Join(s.Dir, session.Name(), todosFile)); list.SessionID != "" {
			lists = append(lists, list)
		}
	}
	return lists, nil
}

// readTodos は todos.json を読む。無い、壊れていればゼロ値。
func readTodos(fsys statefs.FS, path string) record.TodoList {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return record.TodoList{}
	}
	var list record.TodoList
	if json.Unmarshal(data, &list) != nil {
		return record.TodoList{}
	}
	return list
}

// ActiveTaskID はセッションの進行中のタスクのうち、最後に更新されたものの ID。無ければ空。
func (s Store) ActiveTaskID(sessionID string) string {
	if s.Dir == "" || !validSession(sessionID) {
		return ""
	}
	dir := filepath.Join(s.Dir, sessionID)
	var active record.Task
	for _, name := range taskFiles(s.FS, dir) {
		t, ok := readTask(s.FS, filepath.Join(dir, name))
		if ok && t.Status == "in_progress" && (active.ID == "" || t.UpdatedAt.After(active.UpdatedAt)) {
			active = t
		}
	}
	return active.ID
}

// Get はセッションのタスク 1 つを返す。記録が無い、または ID がファイル名に使えなければ false。
func (s Store) Get(sessionID, taskID string) (record.Task, bool) {
	path, ok := s.taskPath(sessionID, taskID)
	if !ok {
		return record.Task{}, false
	}
	return readTask(s.FS, path)
}

// RemoveIfUnchanged はセッションのロックの中でタスク 1 つの記録を読み直し、seen と同じときだけ消して true を返す。
// 終了を確かめた後に書かれた記録 (生き返ったセッションのもの) を消さないため、確認と削除の間の書き込みをここで
// 見分ける (models/work の WorkDismiss)。before は nil でなければ消す直前に同じロックの中で呼び、失敗したら消さない
// (記録を移す先を書いてから消す。park adopt)。
func (s Store) RemoveIfUnchanged(sessionID, taskID string, seen record.Task, before func() error) (bool, error) {
	path, ok := s.taskPath(sessionID, taskID)
	if !ok {
		return false, fmt.Errorf("タスク %s/%s はファイル名に使えない", sessionID, taskID)
	}
	removed := false
	err := s.lockedSession(sessionID, func() error {
		cur, ok := readTask(s.FS, path)
		if !ok || !reflect.DeepEqual(cur, seen) {
			return nil
		}
		if before != nil {
			if err := before(); err != nil {
				return err
			}
		}
		if err := s.FS.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("タスクの記録を消せない: %w", err)
		}
		removed = true
		return nil
	})
	return removed, err
}

// Dismiss は終了したセッションのタスク 1 つの記録を、完了しているかを問わず消す (依存図の Dismiss、#337)。
// exited はセッションが記録の時刻より後に終了したと確かめる (daemonstate.SessionExited)。確かめられなければ消さない。
// 生きているセッションの記録は次の TaskList で戻るうえ、未完了のものを消すと LiveTaskKept を破るため。
// 確認の後に記録が書き換わっていれば、resume したセッションの書き込みなので消さずに返す。
func (s Store) Dismiss(sessionID, taskID string, exited func(sessionID string, after time.Time) error) error {
	t, ok := s.Get(sessionID, taskID)
	if !ok {
		return fmt.Errorf("タスク %s/%s が無い", sessionID, taskID)
	}
	if err := exited(sessionID, t.UpdatedAt); err != nil {
		return fmt.Errorf("タスク %s/%s は消さない: %w", sessionID, taskID, err)
	}
	_, err := s.RemoveIfUnchanged(sessionID, taskID, t, nil)
	return err
}

func (s Store) taskPath(sessionID, taskID string) (string, bool) {
	if s.Dir == "" || !validSession(sessionID) || !statefile.ValidSessionID(taskID) {
		return "", false
	}
	return filepath.Join(s.Dir, sessionID, taskID+".json"), true
}
