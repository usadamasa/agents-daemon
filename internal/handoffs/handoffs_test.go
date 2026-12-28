package handoffs_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/handoffs"
	"github.com/usadamasa/agents-daemon/internal/ledger"
	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

var t0 = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

const (
	mother   = "s-mother"
	live     = "s-live"
	gone     = "s-gone"
	fresh    = "s-fresh"
	stranger = "s-stranger"
)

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

// gitRepo は dir に branch が name のリポジトリを作る。
func gitRepo(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", name}, {"commit", "-q", "--allow-empty", "-m", "initial"}} {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := statefile.WriteJSONAtomic(statefs.OS(), path, ".test.*", v); err != nil {
		t.Fatal(err)
	}
}

// daemonUp は動いている daemon (このテストの process) の pid と panes の status.json を置く。
func daemonUp(t *testing.T, p apppath.Paths, panes []daemonstate.PaneStatus) {
	t.Helper()
	if err := os.MkdirAll(p.StateDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := daemonstate.WritePIDFile(statefs.OS(), p.PIDFile(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	if err := daemonstate.WriteStatusSnapshot(statefs.OS(), p.StatusFile(), os.Getpid(), "rex", t0, t0, panes); err != nil {
		t.Fatal(err)
	}
}

func handed(t *testing.T, p apppath.Paths, at time.Time, rec lineage.Record) {
	t.Helper()
	if err := lineage.New(p.StateDir()).Put(rec, at); err != nil {
		t.Fatal(err)
	}
}

func session(t *testing.T, p apppath.Paths, s ledger.Session) {
	t.Helper()
	writeJSON(t, filepath.Join(ledger.New(p.StateDir()).Dir, s.SessionID+".json"), s)
}

func work(t *testing.T, p apppath.Paths, w worklog.Record) {
	t.Helper()
	w.Origin, w.Turns, w.StartedAt, w.UpdatedAt = worklog.OriginPrompt, 1, t0, t0
	writeJSON(t, filepath.Join(worklog.New(p.StateDir()).Dir, w.SessionID+".json"), w)
}

func memo(t *testing.T, p apppath.Paths, id, title, status, by string) {
	t.Helper()
	writeJSON(t, filepath.Join(parking.New(p.StateDir()).Dir, id+".json"), parking.Item{
		ID: id, Repo: "/src/x", Title: title, Origin: parking.OriginPlaced, Status: status,
		Sources: []parking.Source{{SessionID: by, CWD: "/src/x", At: t0}},
	})
}

func equal(t *testing.T, got, want protocol.HandoffList) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		t.Errorf("List() =\n%s\nwant\n%s", g, w)
	}
}

// 母艦が別のリポジトリへ起こしたセッションと、その先がメモを渡したセッションが、題、状態、出した PR、置いた open の
// メモと一緒に 1 回で返る。母艦が渡していないセッションは載らない。
func TestList(t *testing.T) {
	p := paths(t)
	repo := gitRepo(t, filepath.Join(t.TempDir(), "other-repo"), "fix-ci")
	daemonUp(t, p, []daemonstate.PaneStatus{
		{PaneID: "p1", SessionID: live, CWD: repo, AgentStatus: "working"},
		{PaneID: "p2", SessionID: stranger, CWD: repo, AgentStatus: "working"},
	})
	session(t, p, ledger.Session{SessionID: live, Name: "fix-ci", CWD: repo, Repo: repo, FirstSeen: t0, LastSeen: t0})
	session(t, p, ledger.Session{SessionID: gone, Name: "old-peer", CWD: "/src/c", Repo: "/src/c", FirstSeen: t0, LastSeen: t0})
	session(t, p, ledger.Session{SessionID: stranger, Name: "stranger", CWD: repo, Repo: repo, FirstSeen: t0, LastSeen: t0})
	work(t, p, worklog.Record{SessionID: live, CWD: repo, Repo: repo, Subject: "CI を直す", Prs: []string{"pr:o/r#12"}})
	ended := t0.Add(time.Hour)
	work(t, p, worklog.Record{SessionID: gone, CWD: "/src/c", Repo: "/src/c", Subject: "メモの件を直す", EndedAt: &ended})
	memo(t, p, "m-open", "テストが遅い", parking.StatusOpen, live)
	memo(t, p, "m-handed", "渡したメモ", parking.StatusHanded, live)
	memo(t, p, "m-stranger", "別の件", parking.StatusOpen, stranger)

	handed(t, p, t0, lineage.Record{Parent: mother, Child: live, Via: lineage.ViaSpawn})
	handed(t, p, t0.Add(time.Minute), lineage.Record{Parent: live, Child: gone, Via: lineage.ViaHand, Memo: "m-handed"})
	handed(t, p, t0.Add(2*time.Minute), lineage.Record{Parent: stranger, Child: "s-strangers-child", Via: lineage.ViaSpawn})
	handed(t, p, t0.Add(3*time.Minute), lineage.Record{Child: "s-app-child", Via: lineage.ViaSpawn})

	got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, got, protocol.HandoffList{
		{
			SessionID: live, SessionName: "fix-ci", Parent: mother, Depth: 1, Via: "spawn", HandedAt: t0,
			Title: "CI を直す", State: "working", CWD: repo, Repo: repo, Branch: "fix-ci",
			Prs: []string{"pr:o/r#12"}, Memos: []protocol.HandoffMemo{{ID: "m-open", Title: "テストが遅い"}},
		},
		{
			SessionID: gone, SessionName: "old-peer", Parent: live, Depth: 2, Via: "hand", Memo: "m-handed", HandedAt: t0.Add(time.Minute),
			Title: "メモの件を直す", State: "exited", CWD: "/src/c", Repo: "/src/c",
			Prs: []string{}, Memos: []protocol.HandoffMemo{},
		},
	})

	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(got); err != nil {
		t.Fatal(err)
	}
	var decoded protocol.HandoffList
	if err := protocol.Decode(&out, "HandoffList", &decoded); err != nil {
		t.Errorf("出力が schema の形でない: %v", err)
	}
}

// 起こした直後で daemon がまだ見ていないセッションと、daemon が動いていないときの渡した先は、終了とは言わず
// unknown で載る。
func TestList_見えていない先はunknown(t *testing.T) {
	t.Run("daemon がまだ見ていない", func(t *testing.T) {
		p := paths(t)
		daemonUp(t, p, nil)
		handed(t, p, t0, lineage.Record{Parent: mother, Child: fresh, Via: lineage.ViaSpawn})
		got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
		if err != nil {
			t.Fatal(err)
		}
		equal(t, got, protocol.HandoffList{{
			SessionID: fresh, Parent: mother, Depth: 1, Via: "spawn", HandedAt: t0, State: "unknown",
			Prs: []string{}, Memos: []protocol.HandoffMemo{},
		}})
	})
	t.Run("daemon が動いていない", func(t *testing.T) {
		p := paths(t)
		session(t, p, ledger.Session{SessionID: live, Name: "fix-ci", CWD: "/src/b", Repo: "/src/b", FirstSeen: t0, LastSeen: t0})
		work(t, p, worklog.Record{SessionID: live, CWD: "/src/b", Repo: "/src/b", Subject: "CI を直す"})
		handed(t, p, t0, lineage.Record{Parent: mother, Child: live, Via: lineage.ViaSpawn})
		got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
		if err != nil {
			t.Fatal(err)
		}
		equal(t, got, protocol.HandoffList{{
			SessionID: live, SessionName: "fix-ci", Parent: mother, Depth: 1, Via: "spawn", HandedAt: t0,
			Title: "CI を直す", State: "unknown", CWD: "/src/b", Repo: "/src/b",
			Prs: []string{}, Memos: []protocol.HandoffMemo{},
		}})
	})
}

// 作業の記録が無く台帳だけにある渡した先は、題を依存図と同じく置き場の名前 (statusline のセッション名が無ければ cwd の
// 末尾) にする。daemon が動いていて pane が無ければ exited。
func TestList_作業の記録が無い先(t *testing.T) {
	p := paths(t)
	daemonUp(t, p, nil)
	session(t, p, ledger.Session{SessionID: gone, Name: "old-peer", CWD: "/src/c", Repo: "/src/c", FirstSeen: t0, LastSeen: t0})
	handed(t, p, t0, lineage.Record{Parent: mother, Child: gone, Via: lineage.ViaFork})
	got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, got, protocol.HandoffList{{
		SessionID: gone, SessionName: "old-peer", Parent: mother, Depth: 1, Via: "fork", HandedAt: t0,
		Title: "c", State: "exited", CWD: "/src/c", Repo: "/src/c",
		Prs: []string{}, Memos: []protocol.HandoffMemo{},
	}})
}

// 渡した先が呼んだセッションへ park hand で渡し返していたら、その先に returned を付ける (models/lineage の ReturnShown)。
// 渡し返していない先には付けない。
func TestList_渡し返した先に印を付ける(t *testing.T) {
	p := paths(t)
	daemonUp(t, p, nil)
	handed(t, p, t0, lineage.Record{Parent: mother, Child: gone, Via: lineage.ViaSpawn})
	handed(t, p, t0.Add(time.Minute), lineage.Record{Parent: gone, Child: fresh, Via: lineage.ViaHand, Memo: "m1"})
	handed(t, p, t0.Add(2*time.Minute), lineage.Record{Parent: fresh, Child: mother, Via: lineage.ViaHand, Memo: "m2"})
	got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
	if err != nil {
		t.Fatal(err)
	}
	returned := map[string]bool{}
	for _, h := range got {
		returned[h.SessionID] = h.Returned
	}
	if want := map[string]bool{gone: false, fresh: true}; !reflect.DeepEqual(returned, want) {
		t.Errorf("returned = %v, want %v", returned, want)
	}
}

// 何も渡していないセッションには空の配列を返す (null にしない)。
func TestList_渡していない(t *testing.T) {
	p := paths(t)
	got, err := handoffs.List(p, protocol.HandoffsRequest{SessionID: mother})
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("List() = %#v, want 空の配列", got)
	}
}

// session_id が無ければ、誰の渡した先かが決まらないので error にする。
func TestList_誰の渡した先か分からない(t *testing.T) {
	if _, err := handoffs.List(paths(t), protocol.HandoffsRequest{}); err == nil {
		t.Error("session_id が空なのに通った")
	}
}
