package tasklog

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/spf13/afero"
)

func setMtime(t *testing.T, s Store, path string, mtime time.Time) {
	t.Helper()
	if err := s.FS.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, s Store, path, data string) {
	t.Helper()
	if err := afero.WriteFile(s.FS, path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPrune(t *testing.T) {
	s := memStore()
	ingest(t, s, "task-create-alpha", "task-create-beta", "task-update-in-progress", "task-update-completed")
	dir := filepath.Join(s.Dir, fixtureSession)
	now := time.Now()

	// alpha (完了) は 1 日を過ぎ、beta (未完了) は 1 日を過ぎたが 1 週間は経っていない。
	setMtime(t, s, filepath.Join(dir, "1.json"), now.Add(-25*time.Hour))
	setMtime(t, s, filepath.Join(dir, "2.json"), now.Add(-25*time.Hour))
	removed, err := s.Prune(now, nil, nil)
	if err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件 (完了したタスクだけ)", removed, err)
	}
	if got := byID(t, s); len(got) != 1 || got["2"].ID != "2" {
		t.Errorf("残ったタスク = %+v, want 2 だけ", got)
	}

	// 1 週間更新されなかった未完了のタスクも消え、空になったセッションのディレクトリも消える。
	setMtime(t, s, filepath.Join(dir, "2.json"), now.Add(-8*24*time.Hour))
	if removed, err := s.Prune(now, nil, nil); err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件", removed, err)
	}
	if _, err := s.FS.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("空のセッションのディレクトリが残っている: %v", err)
	}
}

// keepCompleted が true のセッションの完了タスクは、Retention を過ぎても消さない。未完了のタスクは消す。
func TestPrune_keepCompleted(t *testing.T) {
	s := memStore()
	ingest(t, s, "task-create-alpha", "task-create-beta", "task-update-in-progress", "task-update-completed")
	dir := filepath.Join(s.Dir, fixtureSession)
	now := time.Now()
	setMtime(t, s, filepath.Join(dir, "1.json"), now.Add(-8*24*time.Hour))
	setMtime(t, s, filepath.Join(dir, "2.json"), now.Add(-8*24*time.Hour))

	var asked []string
	keep := func(sessionID string) bool {
		asked = append(asked, sessionID)
		return true
	}
	if removed, err := s.Prune(now, keep, nil); err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件 (未完了のタスクだけ)", removed, err)
	}
	if got := byID(t, s); len(got) != 1 || got["1"].Status != "completed" {
		t.Errorf("残ったタスク = %+v, want 完了した 1 だけ", got)
	}
	if len(asked) == 0 || asked[0] != fixtureSession {
		t.Errorf("keepCompleted に渡したセッション = %v, want %s", asked, fixtureSession)
	}

	// 残す理由が無くなれば、次の掃除で消える。
	if removed, err := s.Prune(now, func(string) bool { return false }, nil); err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件", removed, err)
	}
}

// endpoint が true を返す完了タスク (辺の端点) は CompletedRetention では消さず、Retention で消す (#502)。
// 端点でない完了タスクは今までどおり CompletedRetention で消す。
func TestPrune_edgeEndpoint(t *testing.T) {
	s := memStore()
	ingest(t, s, "task-create-alpha", "task-create-beta", "task-update-in-progress", "task-update-completed")
	dir := filepath.Join(s.Dir, fixtureSession)
	// 2 (beta) も完了にして、端点の 1 と端点でない 2 を並べる。
	writeFile(t, s, filepath.Join(dir, "2.json"), `{"id":"2","session_id":"`+fixtureSession+`","status":"completed"}`)
	now := time.Now()
	setMtime(t, s, filepath.Join(dir, "1.json"), now.Add(-25*time.Hour))
	setMtime(t, s, filepath.Join(dir, "2.json"), now.Add(-25*time.Hour))

	var asked [][2]string
	endpoint := func(sessionID, taskID string) bool {
		asked = append(asked, [2]string{sessionID, taskID})
		return taskID == "1"
	}
	if removed, err := s.Prune(now, nil, endpoint); err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件 (端点でない 2 だけ)", removed, err)
	}
	if got := byID(t, s); len(got) != 1 || got["1"].Status != "completed" {
		t.Errorf("残ったタスク = %+v, want 端点の 1 だけ", got)
	}
	if !slices.Contains(asked, [2]string{fixtureSession, "1"}) {
		t.Errorf("endpoint に渡した組 = %v, want (%s, 1) を含む", asked, fixtureSession)
	}

	// 端点でも Retention を過ぎれば消える。
	setMtime(t, s, filepath.Join(dir, "1.json"), now.Add(-Retention-time.Hour))
	if removed, err := s.Prune(now, nil, endpoint); err != nil || removed != 1 {
		t.Fatalf("Prune() = %d, %v, want 1 件 (Retention を過ぎた端点)", removed, err)
	}
}

// Touch は生きているセッションの未完了のタスクと TodoWrite のリストの mtime を進める。完了したタスクは進めず、
// CompletedRetention で消えるままにする。ほかのセッションは触らない。
func TestTouch(t *testing.T) {
	s := memStore()
	ingest(t, s, "task-create-alpha", "task-create-beta", "task-update-in-progress", "task-update-completed")
	dir := filepath.Join(s.Dir, fixtureSession)
	other := filepath.Join(s.Dir, "other", "1.json")
	if err := s.FS.MkdirAll(filepath.Dir(other), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, s, other, `{"id":"1","status":"pending"}`)
	todos := filepath.Join(dir, todosFile)
	writeFile(t, s, todos, `{"session_id":"x","todos":[]}`)
	now := time.Now().Truncate(time.Second)
	old := now.Add(-8 * 24 * time.Hour)
	completed, pending := filepath.Join(dir, "1.json"), filepath.Join(dir, "2.json")
	for _, p := range []string{completed, pending, todos, other} {
		setMtime(t, s, p, old)
	}

	if err := s.Touch([]string{fixtureSession, "no-record"}, now); err != nil {
		t.Fatalf("Touch() = %v", err)
	}
	for path, want := range map[string]time.Time{pending: now, todos: now, completed: old, other: old} {
		info, err := s.FS.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(want) {
			t.Errorf("%s の mtime = %v, want %v", filepath.Base(path), info.ModTime(), want)
		}
	}
}

func TestTouch_invalidSessionID(t *testing.T) {
	if err := memStore().Touch([]string{"../x"}, time.Now()); err == nil {
		t.Error("ファイル名に使えない ID はエラーになる")
	}
	if err := (Store{}).Touch([]string{"a"}, time.Now()); err != nil {
		t.Errorf("ゼロ値の Store は何もしない: %v", err)
	}
}

func TestPrune_nothingYet(t *testing.T) {
	if removed, err := memStore().Prune(time.Now(), nil, nil); err != nil || removed != 0 {
		t.Errorf("Prune() = %d, %v, want 0, nil", removed, err)
	}
}
