package peers

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/deps/graph"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

var t0 = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

func paths(t *testing.T) apppath.Paths {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	p, err := apppath.FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func work(sid, cwd, subject string) worklog.Record {
	return worklog.Record{SessionID: sid, CWD: cwd, Subject: subject, Origin: worklog.OriginPrompt, Turns: 1, StartedAt: t0, UpdatedAt: t0}
}

// writePeerState は動いている daemon (このテストの process) の pid と panes の status.json、台帳を置く。
func writePeerState(t *testing.T, p apppath.Paths, daemonPID int, panes []daemonstate.PaneStatus, sessions []ledger.Session) {
	t.Helper()
	if err := os.MkdirAll(p.StateDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := daemonstate.WritePIDFile(statefs.OS(), p.PIDFile(), daemonPID); err != nil {
		t.Fatal(err)
	}
	if err := daemonstate.WriteStatusSnapshot(statefs.OS(), p.StatusFile(), os.Getpid(), "rex", t0, t0, panes); err != nil {
		t.Fatal(err)
	}
	dir := ledger.New(p.StateDir()).Dir
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if err := statefile.WriteJSONAtomic(statefs.OS(), filepath.Join(dir, s.SessionID+".json"), ".session.*", s); err != nil {
			t.Fatal(err)
		}
	}
}

func writeWork(t *testing.T, p apppath.Paths, rec worklog.Record) {
	t.Helper()
	dir := worklog.New(p.StateDir()).Dir
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := statefile.WriteJSONAtomic(statefs.OS(), filepath.Join(dir, rec.SessionID+".json"), ".work.*", rec); err != nil {
		t.Fatal(err)
	}
}

// 載るのは、同じ repo で生きているほかのセッションだけ。worktree のセッションも main worktree の repo に数え、題と活動は
// 依存図と同じ規則で決める。
func TestList(t *testing.T) {
	p := paths(t)
	// git の外の cwd は、その cwd 自身が repo の鍵になる。
	const repo, other = "/src/home/a", "/src/home/b"
	const wt = repo + "/.claude/worktrees/wt"
	pane := func(sid, cwd, status, kind string) daemonstate.PaneStatus {
		return daemonstate.PaneStatus{PaneID: "p-" + sid, SessionID: sid, CWD: cwd, AgentStatus: status, AgentKind: kind, LastTickAt: t0}
	}
	record := func(sid, name, cwd, repo string) ledger.Session {
		return ledger.Session{SessionID: sid, Name: name, CWD: cwd, Repo: repo, FirstSeen: t0, LastSeen: t0}
	}
	writePeerState(t, p, os.Getpid(), []daemonstate.PaneStatus{
		pane("self", repo, "working", ""),
		pane("worktree", wt, "blocked", "question"),
		pane("norecord", repo, "done", ""),
		pane("prompted", repo, "done", ""),
		pane("elsewhere", other, "working", ""),
		pane("unseen", repo, "working", ""),
		{PaneID: "shell", CWD: repo},
	}, []ledger.Session{
		record("self", "自分", repo, repo),
		record("worktree", "peer-wt", wt, repo),
		record("norecord", "", repo, repo),
		record("prompted", "peer-p", repo, repo),
		record("elsewhere", "peer-b", other, other),
		record("exited", "peer-x", repo, repo),
	})
	inferred := work("worktree", wt, "最初の prompt")
	inferred.Inferred = "推定の題"
	writeWork(t, p, inferred)
	prompted := work("prompted", repo, "続きを頼む")
	after := t0.Add(time.Second)
	prompted.PromptedAt = &after
	writeWork(t, p, prompted)

	got, err := List(p, protocol.PeersRequest{SessionID: "self", CWD: repo})
	if err != nil {
		t.Fatal(err)
	}
	want := protocol.RepoPeerList{
		{SessionID: "norecord", Title: "a", State: graph.StateDone, CWD: repo},
		{SessionID: "prompted", SessionName: "peer-p", Title: "続きを頼む", State: graph.StateWorking, CWD: repo},
		{SessionID: "worktree", SessionName: "peer-wt", Title: "推定の題", State: graph.StateQuestion, CWD: wt},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List() = %+v\nwant %+v", got, want)
	}
}

// daemon が動いていなければ、残った status.json のセッションを生きているとみなさない。JSON は null でなく [] になる。
func TestList_daemonが動いていなければ空(t *testing.T) {
	p := paths(t)
	const repo = "/src/home/a"
	writePeerState(t, p, 0, []daemonstate.PaneStatus{{PaneID: "p", SessionID: "peer", CWD: repo, AgentStatus: "working"}},
		[]ledger.Session{{SessionID: "peer", CWD: repo, Repo: repo}})

	got, err := List(p, protocol.PeersRequest{SessionID: "self", CWD: repo})
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("List() = %#v, want 空の一覧", got)
	}
}
