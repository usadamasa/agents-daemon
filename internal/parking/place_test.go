package parking

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

// taskWorld はメモの置き場とタスクの記録を同じメモリ上の FS の /state に置く。
type taskWorld struct {
	fs    statefs.FS
	s     Store
	tasks tasklog.Store
}

func newTaskWorld() taskWorld {
	fsys := statefsmem.New()
	return taskWorld{fs: fsys, s: memStoreOn(fsys), tasks: tasklog.NewFS(fsys, "/state")}
}

func (w taskWorld) writeTask(t *testing.T, task record.Task) string {
	t.Helper()
	dir := filepath.Join(w.tasks.Dir, task.SessionID)
	if err := w.fs.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, task.ID+".json")
	if err := afero.WriteFile(w.fs, path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// exited は「終了したと確かめた」の代わり。
func exited(string, time.Time) error { return nil }

// 終了したセッションの未完了のタスクは、kind scope、出自 adopted のメモにしてからタスクの記録を消す。
// メモの repo はタスクの記録の repo の鍵で、worktree (cwd) が消えていても本来の repo になる (#618)。
func TestAdopt_movesTaskToParking(t *testing.T) {
	w := newTaskWorld()
	repo := "/repo"
	cwd := filepath.Join(repo, ".claude", "worktrees", "gone")
	path := w.writeTask(t, record.Task{ID: "4", Subject: "README を直す", Description: "表の列がずれている", Status: "in_progress", SessionID: "dead", CWD: cwd, Repo: repo})

	added, err := w.s.Adopt("dead", "4", w.tasks, exited, testNow)
	if err != nil {
		t.Fatalf("Adopt() error = %v", err)
	}
	item := added.Item
	if !added.Created || item.Kind != KindScope || item.Origin != OriginAdopted || item.Title != "README を直す" || item.Detail != "表の列がずれている" || item.Repo != repo {
		t.Errorf("item = %+v", item)
	}
	if item.DefaultTaken != AdoptedDefault {
		t.Errorf("default_taken = %q", item.DefaultTaken)
	}
	if len(item.Sources) != 1 || item.Sources[0].SessionID != "dead" || item.Sources[0].TaskID != "4" || item.Sources[0].CWD != cwd || !item.Sources[0].At.Equal(testNow) {
		t.Errorf("sources = %+v", item.Sources)
	}
	if _, err := w.fs.Stat(path); !os.IsNotExist(err) {
		t.Errorf("タスクの記録が残った: %v", err)
	}
}

// 完了したタスク、記録の無いタスク、repo の鍵の無い記録 (鍵を残す前に書かれた記録) は移さない
// (AdoptWork と同じ)。
func TestAdopt_rejects(t *testing.T) {
	w := newTaskWorld()
	cwd := "/w"
	done := w.writeTask(t, record.Task{ID: "1", Subject: "済み", Status: "completed", SessionID: "dead", CWD: cwd, Repo: cwd})
	keyless := w.writeTask(t, record.Task{ID: "2", Subject: "鍵が無い", Status: "pending", SessionID: "dead", CWD: cwd})

	for _, c := range []struct{ name, session, task string }{
		{"完了", "dead", "1"},
		{"repo の鍵が無い", "dead", "2"},
		{"記録が無い", "dead", "9"},
		{"ファイル名に使えない", "../x", "1"},
	} {
		if _, err := w.s.Adopt(c.session, c.task, w.tasks, exited, testNow); err == nil {
			t.Errorf("%s: Adopt() error = nil", c.name)
		}
	}
	for _, path := range []string{done, keyless} {
		if _, err := w.fs.Stat(path); err != nil {
			t.Errorf("移さなかったタスクの記録が消えた: %v", err)
		}
	}
	if got, _ := w.s.list(); len(got) != 0 {
		t.Errorf("メモができた: %+v", got)
	}
}

// セッションが終了したと確かめられなければ (daemon が止まっている、pane がある)、メモを書かず記録も消さない
// (models/handoff の LiveTaskKept)。確かめる側にはタスクの記録の時刻を渡す。
func TestAdopt_requiresExitedSession(t *testing.T) {
	w := newTaskWorld()
	cwd := "/w"
	updated := testNow.Add(-time.Hour)
	path := w.writeTask(t, record.Task{ID: "4", Subject: "まだ動いている", Status: "in_progress", SessionID: "alive", CWD: cwd, Repo: cwd, UpdatedAt: updated})
	var askedFor string
	var askedAfter time.Time
	alive := func(sessionID string, after time.Time) error {
		askedFor, askedAfter = sessionID, after
		return errors.New("セッション alive は生きている")
	}

	_, err := w.s.Adopt("alive", "4", w.tasks, alive, testNow)
	if err == nil || !strings.Contains(err.Error(), "生きている") {
		t.Fatalf("Adopt() error = %v, want 生きている", err)
	}
	if askedFor != "alive" || !askedAfter.Equal(updated) {
		t.Errorf("確かめた対象 = %q / %v, want alive / %v", askedFor, askedAfter, updated)
	}
	if _, err := w.fs.Stat(path); err != nil {
		t.Errorf("タスクの記録が消えた: %v", err)
	}
	if got, _ := w.s.list(); len(got) != 0 {
		t.Errorf("メモができた: %+v", got)
	}
}

// 種類は aside / scope / preference の 3 つだけ。task は種類ではない (出自は origin が持つ)。model が置いたメモの出自は placed。
func TestPark_kindAndOrigin(t *testing.T) {
	w := newTaskWorld()
	req := Request{Entry: Entry{Kind: "task", Title: "t"}, SessionID: "s1"}
	if _, err := w.s.Park(req, "/w", w.tasks, testNow); err == nil {
		t.Errorf("Park() が kind task を通した")
	}
	added, err := w.s.Park(Request{Entry: Entry{Kind: KindScope, Title: "t"}, SessionID: "s1"}, "/w", w.tasks, testNow)
	if err != nil || added.Item.Origin != OriginPlaced {
		t.Errorf("Park() = %+v, %v", added, err)
	}
}
