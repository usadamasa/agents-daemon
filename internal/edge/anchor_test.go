package edge

import (
	"testing"
)

func mustAnchor(t *testing.T, s Store, sessionID, cwd, pr string) (Edge, bool) {
	t.Helper()
	e, ok, err := s.Anchor(sessionID, cwd, "", pr, testNow)
	if err != nil {
		t.Fatalf("Anchor() error = %v", err)
	}
	return e, ok
}

func refsOf(t *testing.T, s Store) map[[2]string]Edge {
	t.Helper()
	edges, err := s.Find("", "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]string]Edge{}
	for _, e := range edges {
		got[[2]string{e.Before.Ref, e.After.Ref}] = e
	}
	return got
}

// 渡す側が pr → task だけを書いた PR に、PR を出したセッションから PR への辺を導いた印付きで書く (#487)。
// PR の端点の cwd は、PR が出ている辺の端点から写す。note は端点の番号に揃える。
func TestAnchor_PRの上流が無ければ導く(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#92", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "PR #92 のマージの後", testNow)

	e, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#92")
	if !ok {
		t.Fatal("導かなかった")
	}
	if e.Before.Ref != "sid:A" || e.Before.CWD != "/a" || e.Before.Repo != "/a" || e.After.Ref != "pr:o/r#92" || e.After.CWD != "/h" || !e.Derived || e.Note != "PR #92" || !e.CreatedAt.Equal(testNow) {
		t.Errorf("導いた辺 = %+v", e)
	}
	if got, found := refsOf(t, s)[[2]string{"sid:A", "pr:o/r#92"}]; !found || !got.Derived {
		t.Errorf("書いた辺 = %+v (found %v)", got, found)
	}

	// 2 回目は上流があるので書かない。
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#92"); ok {
		t.Error("上流がある PR に導いた")
	}
}

// PR を after に持つ辺 (人が書いた session → pr、結びつく前のものも) があれば導かない。辺に出ていない PR にも導かない。
func TestAnchor_上流があるか辺に無いPRには導かない(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "session:peer", CWD: "/a"}, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, "", testNow)

	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); ok {
		t.Error("session → pr がある PR に導いた")
	}
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#2"); ok {
		t.Error("辺に出ていない PR に導いた")
	}
	if got := len(refsOf(t, s)); got != 2 {
		t.Errorf("辺の数 = %d, want 2", got)
	}
}

// セッションが自分の PR のマージを待つ (pr → そのセッションのタスクか sid:) なら導かない。導くと待ちの輪になる
// (models/prlink の NoDaemonLoop)。
func TestAnchor_自分のPRを待つセッションには導かない(t *testing.T) {
	for _, after := range []string{"task:A/2", "sid:A"} {
		s := New(t.TempDir())
		mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/a"}, Endpoint{Ref: after, CWD: "/a"}, "", testNow)
		if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); ok {
			t.Errorf("pr → %s がある A に導いた", after)
		}
	}
}

// 導いた後にセッションが自分の PR を待つ辺を書いたら、導いた辺を消す。人が書いた sid → pr は消さない
// (models/prlink の LoopResolved)。
func TestAnchor_自分のPRを待つ形になったら導いた辺を消す(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#2", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	mustAdd(t, s, Endpoint{Ref: "sid:A", CWD: "/a"}, Endpoint{Ref: "pr:o/r#2", CWD: "/h"}, "人が書いた", testNow)

	removed, err := s.Unanchor()
	if err != nil || len(removed) != 0 {
		t.Fatalf("輪が無いのに消した: %+v, %v", removed, err)
	}

	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/a"}, Endpoint{Ref: "task:A/2", CWD: "/a"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#2", CWD: "/a"}, Endpoint{Ref: "task:A/2", CWD: "/a"}, "", testNow)
	removed, err = s.Unanchor()
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].Before.Ref != "sid:A" || removed[0].After.Ref != "pr:o/r#1" {
		t.Errorf("消した辺 = %+v", removed)
	}
	got := refsOf(t, s)
	if _, found := got[[2]string{"sid:A", "pr:o/r#1"}]; found {
		t.Error("導いた辺が残っている")
	}
	if _, found := got[[2]string{"sid:A", "pr:o/r#2"}]; !found {
		t.Error("人が書いた辺を消した")
	}
}

// 導いた辺を人が同じ参照の組で書き直すと、人の辺になる (印が消え、Unanchor の対象から外れる)。
func TestAnchor_人が書き直すと導いた印が消える(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	added := mustAdd(t, s, Endpoint{Ref: "sid:A", CWD: "/a"}, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, "PR #1", testNow)
	if added.Created || added.Edge.Derived {
		t.Errorf("書き直した辺 = %+v", added)
	}
}

// 参照の形が違うものは導かない (エラー)。
func TestAnchor_不正な参照(t *testing.T) {
	s := New(t.TempDir())
	for _, c := range []struct{ sessionID, cwd, pr string }{
		{"", "/a", "pr:o/r#1"},
		{"A", "a", "pr:o/r#1"},
		{"A", "/a", "issue:o/r#1"},
		{"A", "/a", "pr:o/r"},
	} {
		if _, _, err := s.Anchor(c.sessionID, c.cwd, "", c.pr, testNow); err == nil {
			t.Errorf("Anchor(%q, %q, %q) にエラーが無い", c.sessionID, c.cwd, c.pr)
		}
	}
}

// AnchorAlone は辺に出ていない PR にも、出したセッションから PR への辺を導いた印付きで書く (#610)。PR の端点の
// cwd と repo は写す元の辺が無いので、セッションのものにする。2 回目は書かない。
func TestAnchorAlone_辺に出ていないPRへ導く(t *testing.T) {
	s := New(t.TempDir())
	e, ok, err := s.AnchorAlone("A", "/a/.claude/worktrees/x", "/a", "pr:o/r#7", testNow)
	if err != nil || !ok {
		t.Fatalf("AnchorAlone() = %v, %v", ok, err)
	}
	if e.Before.Ref != "sid:A" || e.Before.Repo != "/a" || e.After.Ref != "pr:o/r#7" || e.After.CWD != "/a/.claude/worktrees/x" || e.After.Repo != "/a" || !e.Derived || e.Note != "PR #7" {
		t.Errorf("導いた辺 = %+v", e)
	}
	if _, ok, err := s.AnchorAlone("A", "/a", "/a", "pr:o/r#7", testNow); ok || err != nil {
		t.Errorf("2 回目に書いた: %v, %v", ok, err)
	}
	if got := len(refsOf(t, s)); got != 1 {
		t.Errorf("辺の数 = %d, want 1", got)
	}
}

// AnchorAlone も、自分の PR を待つ辺があるセッションと、人が外した組には導かない (NoDaemonLoop、NoRederive)。
func TestAnchorAlone_自分の待ちと外した組には導かない(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/a"}, Endpoint{Ref: "task:A/2", CWD: "/a"}, "", testNow)
	if _, ok, err := s.AnchorAlone("A", "/a", "", "pr:o/r#1", testNow); ok || err != nil {
		t.Errorf("自分の PR を待つ A に導いた: %v, %v", ok, err)
	}

	mustAdd(t, s, Endpoint{Ref: "sid:A", CWD: "/a"}, Endpoint{Ref: "pr:o/r#2", CWD: "/a"}, "", testNow)
	mustRemove(t, s, Endpoint{Ref: "sid:A", CWD: "/a"}, Endpoint{Ref: "pr:o/r#2", CWD: "/a"})
	if _, ok, err := s.AnchorAlone("A", "/a", "", "pr:o/r#2", testNow); ok || err != nil {
		t.Errorf("人が外した組を導き直した: %v, %v", ok, err)
	}
}

// Decline で記録した組は、辺が無くても導かない。RemoveByEndpoint は記録しない (終了したセッションを外した後に
// resume したセッションの辺は導き直す、#484)。
func TestDecline_記録した組には導かない(t *testing.T) {
	s := New(t.TempDir())
	if _, ok, err := s.AnchorAlone("A", "/a", "", "pr:o/r#1", testNow); !ok || err != nil {
		t.Fatalf("AnchorAlone() = %v, %v", ok, err)
	}
	if removed, err := s.RemoveByEndpoint("pr:o/r#1"); err != nil || len(removed) != 1 {
		t.Fatalf("RemoveByEndpoint() = %+v, %v", removed, err)
	}
	if _, ok, err := s.AnchorAlone("A", "/a", "", "pr:o/r#1", testNow); !ok || err != nil {
		t.Fatalf("RemoveByEndpoint の後に導かなかった: %v, %v", ok, err)
	}
	if _, err := s.RemoveByEndpoint("pr:o/r#1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DismissPR("pr:O/r#2", []string{"B"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.AnchorAlone("B", "/b", "", "pr:o/r#2", testNow); ok || err != nil {
		t.Errorf("記録した組を導いた: %v, %v", ok, err)
	}
}

// 導いた辺の PR を、別の綴り (owner/repo の大文字小文字違い) の辺が待っても、同じ PR として上流ありと見て導き直さない。
// GitHub の owner/repo は大文字小文字を区別しない。
func TestAnchor_綴りの違う同じPRには導き直さない(t *testing.T) {
	s := New(t.TempDir())
	if _, ok, err := s.AnchorAlone("A", "/a", "", "pr:o/r#1", testNow); !ok || err != nil {
		t.Fatalf("AnchorAlone() = %v, %v", ok, err)
	}
	mustAdd(t, s, Endpoint{Ref: "pr:O/R#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:O/R#1"); ok {
		t.Error("綴りの違う同じ PR に導いた")
	}
	if _, ok, err := s.AnchorAlone("B", "/b", "", "pr:O/r#1", testNow); ok || err != nil {
		t.Errorf("綴りの違う同じ PR に AnchorAlone で導いた: %v, %v", ok, err)
	}
}

// 記録の repo の鍵を渡されたら before の repo はそれにする。worktree が消えた cwd から求め直すと、鍵が worktree の
// パスになる (#606)。
func TestAnchor_渡したrepoの鍵をbeforeに使う(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#5", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)

	gone := "/nonexistent/repo/.claude/worktrees/x"
	e, ok, err := s.Anchor("A", gone, "/nonexistent/repo", "pr:o/r#5", testNow)
	if err != nil || !ok {
		t.Fatalf("Anchor() = %v, %v", ok, err)
	}
	if e.Before.CWD != gone || e.Before.Repo != "/nonexistent/repo" {
		t.Errorf("before = %+v", e.Before)
	}
}
