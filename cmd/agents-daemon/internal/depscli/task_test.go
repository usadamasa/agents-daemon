package depscli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/eventlog"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// runTask は `task <sub>` に stdin を渡す。
func runTask(t *testing.T, sub, stdin string) (stdout string, err error) {
	t.Helper()
	cmd := newTaskCmd()
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{sub})
	err = cmd.Execute()
	return out.String(), err
}

// task dismiss は task: と sid: の参照を受け、終了を確かめられなければ (ここでは daemon が動いていない) error にする。
// 終了の確かめの分岐は tasklog と worklog の Dismiss のテストが持つ。
func TestTaskDismissCmd(t *testing.T) {
	testEnv(t)
	for stdin, want := range map[string]string{
		`{"ref": "todo:dead/0"}`:         "task:<session_id>/<task_id> か sid:<session_id>",
		`{"ref": "sid:dead"}`:            "作業の記録が無い",
		`{"ref": "task:dead/4"}`:         "が無い",
		`{"refs": ["task:dead/4"]}`:      "refs",
		`{"ref": "task:dead/4", "x": 1}`: "x",
	} {
		if _, err := runTask(t, "dismiss", stdin); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want %q を含む", stdin, err, want)
		}
	}
	root := testEnv(t)
	state := filepath.Join(root, "state", "agents-daemon")
	writeFile(t, filepath.Join(state, "tasks", "dead", "4.json"), `{"id": "4", "status": "pending", "session_id": "dead", "updated_at": "2026-10-18T09:00:00Z"}`)
	writeFile(t, filepath.Join(state, "work", "gone.json"), `{"session_id": "gone", "cwd": "/w", "subject": "s", "turns": 1, "started_at": "2026-10-18T09:00:00Z", "updated_at": "2026-10-18T09:00:00Z"}`)
	for _, stdin := range []string{`{"ref": "task:dead/4"}`, `{"ref": "sid:gone"}`} {
		if _, err := runTask(t, "dismiss", stdin); err == nil || !strings.Contains(err.Error(), "daemon が動いていない") {
			t.Errorf("%s: error = %v, want daemon が動いていない", stdin, err)
		}
	}
}

// 消したタスク・作業と消さなかった理由を出来事のログに書き、subject は書かない。
func TestDismiss_eventLog(t *testing.T) {
	m := newMemState(t)
	m.write(t, "tasks/dead/4.json", `{"id": "4", "subject": "秘密のタスク", "status": "completed", "session_id": "dead"}`)
	m.write(t, "work/gone.json", `{"session_id": "gone", "cwd": "/w", "subject": "秘密の作業", "turns": 1, "started_at": "2026-10-18T09:00:00Z", "updated_at": "2026-10-18T09:00:00Z"}`)
	now := time.Now()
	exited := func(string, time.Time) error { return nil }
	for _, r := range []string{"task:dead/4", "sid:gone"} {
		if err := m.dismiss("viewer", r, exited, now); err != nil {
			t.Fatal(err)
		}
		if err := m.dismiss("viewer", r, exited, now); err == nil {
			t.Fatalf("%s: 消した記録をもう一度消せた", r)
		}
	}
	for _, rel := range []string{"tasks/dead/4.json", "work/gone.json"} {
		if m.exists(t, rel) {
			t.Errorf("記録が残った: %s", rel)
		}
	}
	got := m.eventLines(t)
	equalLines(t, got, []string{
		"task.dismiss session=viewer from_session=dead task=4",
		`task.dismiss.failed session=viewer ref=task:dead/4 reason="タスク dead/4 が無い"`,
		"work.dismiss session=viewer from_session=gone edges=0",
		`work.dismiss.failed session=viewer ref=sid:gone reason="セッション gone の作業の記録が無い"`,
	})
	if strings.Contains(strings.Join(got, "\n"), "秘密") {
		t.Errorf("subject をログに書いた:\n%s", strings.Join(got, "\n"))
	}
}

// sid: を外すと、before でも after でもそのセッションを端点に持つ辺が消える。ほかの辺は残る。
// 作業の記録が無く辺の端点だけで残っているセッションも外せる (#484)。
func TestDismiss_sessionEdges(t *testing.T) {
	for name, withWork := range map[string]bool{"辺の端点だけ": false, "作業の記録あり": true} {
		t.Run(name, func(t *testing.T) {
			m := newMemState(t)
			addEdge(t, m.edges, "pr:o/r#1", "sid:gone")
			addEdge(t, m.edges, "sid:peer", "sid:gone")
			addEdge(t, m.edges, "pr:o/r#1", "sid:peer")
			if withWork {
				m.write(t, "work/gone.json", `{"session_id": "gone", "cwd": "/w", "subject": "s", "turns": 1, "started_at": "2026-10-18T09:00:00Z", "updated_at": "2026-10-18T09:00:00Z"}`)
			}
			exited := func(string, time.Time) error { return nil }
			if err := m.dismiss("viewer", "sid:gone", exited, time.Now()); err != nil {
				t.Fatal(err)
			}
			got, err := m.edges.Find("", "")
			if err != nil || len(got) != 1 || got[0].Before.Ref != "pr:o/r#1" || got[0].After.Ref != "sid:peer" {
				t.Errorf("残った辺 = %+v, %v", got, err)
			}
			if m.exists(t, "work/gone.json") {
				t.Error("作業の記録が残った")
			}
			equalLines(t, m.eventLines(t), []string{"work.dismiss session=viewer from_session=gone edges=2"})
		})
	}
}

// 終了を確かめられないセッションの辺と作業の記録は消さない。確かめる時刻には端点の辺の最も新しい created_at を渡す
// (辺を書いた後に status.json が更新されていなければ、終了したとは言えない)。
func TestDismiss_sessionEdgesKeptUnlessExited(t *testing.T) {
	m := newMemState(t)
	addEdge(t, m.edges, "pr:o/r#1", "sid:alive")
	m.write(t, "work/alive.json", `{"session_id": "alive", "cwd": "/w", "subject": "s", "turns": 1, "started_at": "2026-10-18T09:00:00Z", "updated_at": "2026-10-18T09:00:00Z"}`)
	var checked []time.Time
	exited := func(_ string, after time.Time) error {
		checked = append(checked, after)
		return errors.New("生きている")
	}
	err := m.dismiss("viewer", "sid:alive", exited, time.Now())
	if err == nil || !strings.Contains(err.Error(), "生きている") {
		t.Fatalf("error = %v", err)
	}
	if got, _ := m.edges.Find("", ""); len(got) != 1 {
		t.Errorf("辺が消えた: %+v", got)
	}
	if _, ok := m.works.Get("alive"); !ok {
		t.Errorf("作業の記録が消えた")
	}
	if len(checked) == 0 || !checked[0].Equal(testEdgeTime) {
		t.Errorf("確かめた時刻 = %v, want %v", checked, testEdgeTime)
	}
}

// 済んだ (merged / closed) issue / PR を外すと、それを端点に持つ辺が消え、依存図からカードが消える。済んでいない参照と
// 写しの無い参照は外さず、辺を残す。
func TestDismiss_completedRef(t *testing.T) {
	m := newMemState(t)
	edges := m.edges
	addEdge(t, edges, "pr:o/r#1", "sid:peer")
	addEdge(t, edges, "task:s/1", "pr:o/r#1")
	addEdge(t, edges, "pr:o/r#2", "sid:peer")
	addEdge(t, edges, "task:s/1", "issue:o/r#4")
	m.write(t, "work/issuer.json", `{"session_id": "issuer", "cwd": "/w", "subject": "s", "turns": 1, "prs": ["pr:O/r#1"], "started_at": "2026-10-18T09:00:00Z", "updated_at": "2026-10-18T09:00:00Z"}`)
	for r, state := range map[string]string{"pr:o/r#1": refstate.StateMerged, "pr:o/r#2": refstate.StateOpen, "issue:o/r#4": refstate.StateClosed} {
		if err := m.refs.Put(refstate.Record{Ref: r, State: state, CheckedAt: testEdgeTime}); err != nil {
			t.Fatal(err)
		}
	}
	exited := func(string, time.Time) error { return errors.New("呼ばない") }
	for _, r := range []string{"pr:o/r#1", "issue:o/r#4"} {
		if err := m.dismiss("viewer", r, exited, time.Now()); err != nil {
			t.Fatalf("%s: %v", r, err)
		}
	}
	for _, r := range []string{"pr:o/r#2", "pr:o/r#3"} {
		if err := m.dismiss("viewer", r, exited, time.Now()); err == nil {
			t.Errorf("%s: 済んでいない参照を外した", r)
		}
	}
	got, err := edges.Find("", "")
	if err != nil || len(got) != 1 || got[0].Before.Ref != "pr:o/r#2" {
		t.Errorf("残った辺 = %+v, %v", got, err)
	}
	// 外した PR からは、PR を出したセッション (作業の記録の prs) へも、外した辺の sid: へも導き直さない。
	for _, sessionID := range []string{"issuer", "peer"} {
		if _, ok, err := edges.AnchorAlone(sessionID, "/w", "", "pr:o/r#1", time.Now()); ok || err != nil {
			t.Errorf("%s から外した PR へ導き直した: %v, %v", sessionID, ok, err)
		}
	}
	equalLines(t, m.eventLines(t), []string{
		"ref.dismiss session=viewer ref=pr:o/r#1 edges=2",
		"ref.dismiss session=viewer ref=issue:o/r#4 edges=1",
		`ref.dismiss.failed session=viewer ref=pr:o/r#2 reason="pr:o/r#2 は済んでいない (open)"`,
		`ref.dismiss.failed session=viewer ref=pr:o/r#3 reason="pr:o/r#3 は済んでいない (状態を引いていない)"`,
	})
}

// testEdgeTime は addEdge が辺に書く created_at。
var testEdgeTime = time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)

func addEdge(t *testing.T, s edge.Store, before, after string) {
	t.Helper()
	if _, err := s.Add(edge.Endpoint{Ref: before, CWD: "/w"}, edge.Endpoint{Ref: after, CWD: "/w"}, "", testEdgeTime); err != nil {
		t.Fatal(err)
	}
}

// memState は辺、写し、作業とタスクの記録、出来事のログを同じメモリ上の FS の /state に置く。辺の repo の鍵は
// git を起こさず cwd そのもの (テストの cwd はどれも git の外)。
type memState struct {
	fs     statefs.FS
	events eventlog.Log
	edges  edge.Store
	refs   refstate.Store
	works  worklog.Store
	tasks  tasklog.Store
}

func newMemState(t *testing.T) memState {
	t.Helper()
	fsys := statefsmem.New()
	m := memState{
		fs:     fsys,
		events: eventlog.NewFS(fsys, "/state"),
		edges:  edge.NewFS(fsys, "/state"),
		refs:   refstate.NewFS(fsys, "/state"),
		works:  worklog.NewFS(fsys, "/state"),
		tasks:  tasklog.NewFS(fsys, "/state"),
	}
	m.edges.RepoKey = func(cwd string) string { return cwd }
	return m
}

// path は /state からの相対 rel のパス。
func (m memState) path(rel string) string {
	return filepath.Join("/state", rel)
}

// write は /state からの相対 rel にファイルを書く。
func (m memState) write(t *testing.T, rel, content string) {
	t.Helper()
	if err := m.fs.MkdirAll(filepath.Dir(m.path(rel)), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := m.fs.OpenFile(m.path(rel), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// exists は /state からの相対 rel のファイルがあるか。
func (m memState) exists(t *testing.T, rel string) bool {
	t.Helper()
	_, err := m.fs.Stat(m.path(rel))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func (m memState) dismiss(viewer, r string, exited func(string, time.Time) error, now time.Time) error {
	return dismiss(m.events, m.tasks, m.works, m.edges, m.refs, viewer, r, exited, now)
}

// eventLines は出来事のログの行から時刻を落としたもの。ファイルが無ければ nil。
func (m memState) eventLines(t *testing.T) []string {
	t.Helper()
	f, err := m.fs.Open(eventlog.Path(m.events.StateDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return splitEventLines(data)
}
