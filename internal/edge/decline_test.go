package edge

import (
	"os"
	"path/filepath"
	"testing"
)

func mustRemove(t *testing.T, s Store, before, after Endpoint) {
	t.Helper()
	removed, err := s.Remove(before, after)
	if err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if !removed.Removed {
		t.Fatalf("%s → %s を消せなかった", before.Ref, after.Ref)
	}
}

// declinedOf は組 (before、after) の「導かない」の記録のファイルの情報。無ければ ok が false。
func declinedOf(t *testing.T, s Store, before, after string) (os.FileInfo, bool) {
	t.Helper()
	info, err := os.Stat(declinePath(s.Dir, before, after))
	if err != nil {
		return nil, false
	}
	return info, true
}

// 人が pr → sid を `edge rm` (アプリの Unlink も) で消したら、その組は導き直さない (#576、models/prlink の NoRederive)。
// 導いた辺でも人が書いた辺でも同じ。
func TestAnchor_人が消した組には導き直さない(t *testing.T) {
	for _, derived := range []bool{true, false} {
		s := New(t.TempDir())
		mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
		if derived {
			if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
				t.Fatal("導かなかった")
			}
		} else {
			mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
		}
		mustRemove(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})

		if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); ok {
			t.Errorf("人が消した組を導き直した (derived %v)", derived)
		}
		if _, found := refsOf(t, s)[[2]string{"pr:o/r#1", "sid:A"}]; found {
			t.Errorf("消した辺が残っている (derived %v)", derived)
		}
	}
}

// 「導かない」は組ごと。ほかのセッションやほかの PR には導く。pr → sid でない辺を消しても記録しない。
func TestAnchor_導かないの記録は組ごと(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#2", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	mustRemove(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})

	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#2"); !ok {
		t.Error("別の PR に導かなかった")
	}
	if _, ok := mustAnchor(t, s, "B", "/b", "pr:o/r#1"); !ok {
		t.Error("別のセッションに導かなかった")
	}

	mustRemove(t, s, Endpoint{Ref: "pr:o/r#2", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"})
	if _, found := declinedOf(t, s, "pr:o/r#2", "task:H/1"); found {
		t.Error("pr → sid でない辺の削除を記録した")
	}
}

// 「導かない」の照合は PR の owner/repo の大文字小文字を区別しない (#715)。記録は gh の URL の綴り、待つ辺は
// 人の書いた綴りで来る。GitHub は区別しない。
func TestAnchor_導かないの記録は大文字小文字を区別しない(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:Owner/Repo#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:Owner/Repo#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
	mustRemove(t, s, Endpoint{Ref: "pr:Owner/Repo#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})

	if _, ok := mustAnchor(t, s, "A", "/a", "pr:owner/repo#1"); ok {
		t.Error("別の綴りの参照から、人が消した組を導き直した")
	}

	mustAdd(t, s, Endpoint{Ref: "pr:owner/repo#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
	mustRemove(t, s, Endpoint{Ref: "pr:owner/repo#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:OWNER/REPO#1"); ok {
		t.Error("書き直してから消した組を、別の綴りで導き直した")
	}
	mustAdd(t, s, Endpoint{Ref: "pr:OWNER/REPO#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
	if _, found := declinedOf(t, s, "pr:owner/repo#1", "sid:A"); found {
		t.Error("別の綴りで書き直した組の記録が残っている")
	}
}

// 人が同じ組を `edge add` で書き直したら、「導かない」の記録を外す。
func TestAdd_人が書き直したら導かないの記録を外す(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	mustRemove(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})
	if _, found := declinedOf(t, s, "pr:o/r#1", "sid:A"); !found {
		t.Fatal("消した組を記録していない")
	}

	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
	if _, found := declinedOf(t, s, "pr:o/r#1", "sid:A"); found {
		t.Error("書き直した組の記録が残っている")
	}
}

// 記録は保持期間 (Retention) で Prune が消す。導きが記録で飛ばした回に mtime を進めるので、導く条件が揃っている間は
// 消えない (models/prlink の TouchDecline)。
func TestPrune_導かないの記録は飛ばした回から保持期間で消える(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	mustRemove(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"})
	old := testNow.Add(-Retention - 1)
	if err := os.Chtimes(filepath.Join(s.Dir, edgeID("pr:o/r#1", "sid:A")+".declined"), old, old); err != nil {
		t.Fatal(err)
	}
	// 辺の側は消えないよう、今の時刻に揃える。
	if err := s.TouchBefore(map[string]bool{"pr:o/r#1": true}, testNow); err != nil {
		t.Fatal(err)
	}

	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); ok {
		t.Fatal("人が消した組を導き直した")
	}
	info, found := declinedOf(t, s, "pr:o/r#1", "sid:A")
	if !found || !info.ModTime().Equal(testNow) {
		t.Fatalf("導きを飛ばした回に記録の mtime を進めていない: %v (found %v)", info, found)
	}
	if n, err := s.Prune(testNow); err != nil || n != 0 {
		t.Errorf("Prune() = %d, %v; 飛ばした直後の記録を消した", n, err)
	}

	later := testNow.Add(Retention + 1)
	if _, err := s.Prune(later); err != nil {
		t.Fatal(err)
	}
	if _, found := declinedOf(t, s, "pr:o/r#1", "sid:A"); found {
		t.Error("保持期間を過ぎた記録が残っている")
	}
}

// Withdraw は取りやめた PR から導いた辺だけを消し、人の辺は消さない。「導かない」は記録しない
// (models/prlink の NoDroppedDerived)。
func TestWithdraw_導いた辺だけを消し記録しない(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("導かなかった")
	}
	for _, pair := range [][2]Endpoint{
		{{Ref: "pr:o/r#1", CWD: "/h"}, {Ref: "sid:A", CWD: "/a"}},
		{{Ref: "pr:o/r#1", CWD: "/h"}, {Ref: "task:H/1", CWD: "/h"}},
	} {
		if _, err := s.Withdraw(pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	got := refsOf(t, s)
	if _, found := got[[2]string{"pr:o/r#1", "sid:A"}]; found {
		t.Error("導いた辺が残っている")
	}
	if _, found := got[[2]string{"pr:o/r#1", "task:H/1"}]; !found {
		t.Error("人の辺を消した")
	}
	if _, found := declinedOf(t, s, "pr:o/r#1", "sid:A"); found {
		t.Error("取りやめで消した組を「導かない」と記録した")
	}
}

// 掃除 (Sweep) は edges/.lock の中で辺を読み直し、導いた辺は消さない。人の辺は消し、「導かない」は記録しない
// (models/prlink の KeepDerived、SweepLocked)。
func TestSweep_導いた辺を残し人の辺を消す(t *testing.T) {
	s := New(t.TempDir())
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "task:H/1", CWD: "/h"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:B", CWD: "/b"}, "", testNow)
	mustAdd(t, s, Endpoint{Ref: "pr:o/r#1", CWD: "/h"}, Endpoint{Ref: "sid:A", CWD: "/a"}, "", testNow)
	// 掃除の呼び手が読んだ時点では人の辺で、その後に導いた印を付け直した辺。
	snapshot := refsOf(t, s)[[2]string{"pr:o/r#1", "sid:A"}]
	if _, ok := mustAnchor(t, s, "A", "/a", "pr:o/r#1"); !ok {
		t.Fatal("印を付けなかった")
	}

	for _, e := range []Edge{snapshot, refsOf(t, s)[[2]string{"pr:o/r#1", "task:H/1"}], refsOf(t, s)[[2]string{"pr:o/r#1", "sid:B"}]} {
		if _, err := s.Sweep(e.Before, e.After); err != nil {
			t.Fatal(err)
		}
	}
	got := refsOf(t, s)
	if _, found := got[[2]string{"pr:o/r#1", "sid:A"}]; !found {
		t.Error("導いた辺を消した")
	}
	for _, pair := range [][2]string{{"pr:o/r#1", "task:H/1"}, {"pr:o/r#1", "sid:B"}} {
		if _, found := got[pair]; found {
			t.Errorf("人の辺 %v が残っている", pair)
		}
	}
	if _, found := declinedOf(t, s, "pr:o/r#1", "sid:B"); found {
		t.Error("掃除で消した組を「導かない」と記録した")
	}
}
