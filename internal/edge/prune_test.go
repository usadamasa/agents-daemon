package edge

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func touch(t *testing.T, s Store, path string, age time.Duration) {
	t.Helper()
	if err := s.FS.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := afero.WriteFile(s.FS, path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := testNow.Add(-age)
	if err := s.FS.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// TaskEndpoints は before と after のどちらかで task: の端点になっているタスクだけを当てる。sid: の端点は、そのセッションの
// タスクを端点にしない。辺の無い置き場はどのタスクも当てない。
func TestTaskEndpoints(t *testing.T) {
	s := memStore()
	if endpoint, err := s.TaskEndpoints(); err != nil || endpoint("S", "1") {
		t.Fatalf("辺の無い置き場の TaskEndpoints() = %v, (S, 1) を端点としない", err)
	}
	for _, pair := range [][2]string{{"task:U/1", "task:D/3"}, {"sid:S", "pr:o/r#1"}} {
		if _, err := s.Add(Endpoint{Ref: pair[0], CWD: "/w"}, Endpoint{Ref: pair[1], CWD: "/w"}, "", testNow); err != nil {
			t.Fatal(err)
		}
	}
	endpoint, err := s.TaskEndpoints()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		session, task string
		want          bool
	}{{"U", "1", true}, {"D", "3", true}, {"D", "1", false}, {"S", "1", false}} {
		if got := endpoint(c.session, c.task); got != c.want {
			t.Errorf("endpoint(%s, %s) = %v, want %v", c.session, c.task, got, c.want)
		}
	}
}

// Prune は Retention 更新の無い辺と消し損ねた一時ファイルを消し、新しいものとロックは残す。
func TestPrune(t *testing.T) {
	s := memStore()
	old := filepath.Join(s.Dir, "old.json")
	tmp := filepath.Join(s.Dir, ".edge.123")
	fresh := filepath.Join(s.Dir, "fresh.json")
	lock := filepath.Join(s.Dir, lockFile)
	touch(t, s, old, Retention)
	touch(t, s, tmp, Retention+time.Hour)
	touch(t, s, fresh, Retention-time.Hour)
	touch(t, s, lock, Retention+time.Hour)
	defer func() {
		if _, err := s.FS.Stat(lock); err != nil {
			t.Errorf("ロックが消えた: %v", err)
		}
	}()

	removed, err := s.Prune(testNow)
	if err != nil || removed != 2 {
		t.Fatalf("Prune() = %d, %v, want 2", removed, err)
	}
	for _, p := range []string{old, tmp} {
		if _, err := s.FS.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s が残った (err=%v)", p, err)
		}
	}
	if _, err := s.FS.Stat(fresh); err != nil {
		t.Errorf("新しい辺が消えた: %v", err)
	}
}

// 同じ辺を登録し直すと mtime が進み、保持期間を数え直す。
func TestPrune_reAddRefreshes(t *testing.T) {
	s := memStore()
	before, after := Endpoint{Ref: "session:a", CWD: "/home/a"}, Endpoint{Ref: "session:b", CWD: "/home/b"}
	added := mustAdd(t, s, before, after, "", testNow)
	path := filepath.Join(s.Dir, added.Edge.ID+".json")
	stale := testNow.Add(-Retention)
	if err := s.FS.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, before, after, "", testNow)

	if removed, err := s.Prune(testNow.Add(time.Hour)); err != nil || removed != 0 {
		t.Errorf("Prune() = %d, %v, want 0", removed, err)
	}
}

// agedEdge は before → after の辺を書き、mtime を Retention より前にする。ファイルのパスを返す。
func agedEdge(t *testing.T, s Store, before, after string) string {
	t.Helper()
	added := mustAdd(t, s, Endpoint{Ref: before, CWD: "/home/a"}, Endpoint{Ref: after, CWD: "/home/b"}, "", testNow)
	path := filepath.Join(s.Dir, added.Edge.ID+".json")
	stale := testNow.Add(-Retention - time.Hour)
	if err := s.FS.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertModTime(t *testing.T, s Store, path string, touched bool) {
	t.Helper()
	info, err := s.FS.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.ModTime().Equal(testNow); got != touched {
		t.Errorf("%s の mtime = %v, 進んだか = %v, want %v", path, info.ModTime(), got, touched)
	}
}

// TouchSessions は生きているセッションを端点に持つ辺 (sid: と task:、before と after のどちらでも) の mtime を進める。
func TestTouchSessions(t *testing.T) {
	s := memStore()
	sidBefore := agedEdge(t, s, "sid:live", "sid:gone")
	taskAfter := agedEdge(t, s, "sid:gone", "task:live/1")
	unrelated := agedEdge(t, s, "sid:gone", "task:other/1")
	unbound := agedEdge(t, s, "session:live", "pr:o/r#1")

	if err := s.TouchSessions([]string{"live"}, testNow); err != nil {
		t.Fatalf("TouchSessions() = %v", err)
	}
	assertModTime(t, s, sidBefore, true)
	assertModTime(t, s, taskAfter, true)
	assertModTime(t, s, unrelated, false)
	assertModTime(t, s, unbound, false)

	if removed, err := s.Prune(testNow); err != nil || removed != 2 {
		t.Errorf("Prune() = %d, %v, want 2 (進めなかった辺だけ)", removed, err)
	}
}

// TouchBefore は before の参照が refs にある辺の mtime を進める。after だけにある辺は進めない。
func TestTouchBefore(t *testing.T) {
	s := memStore()
	open := agedEdge(t, s, "pr:o/r#1", "task:a/1")
	afterOnly := agedEdge(t, s, "sid:a", "pr:o/r#1")
	merged := agedEdge(t, s, "pr:o/r#2", "task:a/2")

	if err := s.TouchBefore(map[string]bool{"pr:o/r#1": true}, testNow); err != nil {
		t.Fatalf("TouchBefore() = %v", err)
	}
	assertModTime(t, s, open, true)
	assertModTime(t, s, afterOnly, false)
	assertModTime(t, s, merged, false)
}

func TestTouch_noDir(t *testing.T) {
	missing := NewFS(statefsmem.New(), "/missing")
	for _, s := range []Store{{}, missing} {
		if err := s.TouchSessions([]string{"a"}, testNow); err != nil {
			t.Errorf("TouchSessions() = %v", err)
		}
		if err := s.TouchBefore(map[string]bool{"a": true}, testNow); err != nil {
			t.Errorf("TouchBefore() = %v", err)
		}
	}
	if _, err := missing.FS.Stat(missing.Dir); !os.IsNotExist(err) {
		t.Errorf("Touch は edges/ を作らない (err=%v)", err)
	}
}

func TestPrune_noDir(t *testing.T) {
	for _, s := range []Store{{}, NewFS(statefsmem.New(), "/missing")} {
		if removed, err := s.Prune(testNow); err != nil || removed != 0 {
			t.Errorf("Prune() = %d, %v", removed, err)
		}
	}
}
