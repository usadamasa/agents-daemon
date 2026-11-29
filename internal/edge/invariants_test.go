package edge

// 辺の置き場が交錯しても破ってはいけないことを、実物の Store を goroutine で交錯させて確かめる。辺には models/handoff の
// 不変条件は無い (受け渡しに絡まない) ので、ここで見るのは置き場の形: 参照の組ごとにファイルは 1 つで id はその組から
// 決まる、残っている辺は書いた辺のどれかそのもの、Find は端点の一致で絞る。結びつけとの交錯は bind_invariants_test.go。
// seed が固定するのは各 goroutine の手で、交錯はスケジューラが決める。反例が出たらコードを直すか挙動を正当化する。

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Add は端点ごとに git を起こす (gitrepo.RepoKey) ので、回数は monitor や parking より少なめにする。
const (
	edgeTraces  = 20
	edgeWriters = 3
	edgeSteps   = 5
)

// edgeRefs は端点に使う参照。task と sid は別のセッションにする (同じセッションの組は Add が拒む)。
var edgeRefs = []string{"session:a", "session:b", "issue:usadamasa/agents-daemon#1", "task:s1/2", "sid:s2"}

func TestStore_交錯しても参照の組ごとに1つの辺になる(t *testing.T) {
	removedSome := 0
	defer func() {
		if removedSome == 0 {
			t.Errorf("Remove が一度も辺を消さなかった (入力の生成を見直す)")
		}
	}()
	for seed := range edgeTraces {
		s := New(t.TempDir())
		var mu sync.Mutex
		written := map[string]Edge{} // id ごとに、書いた辺の候補のうち最後に見たもの (note で書いた側が分かる)
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		failures := make(chan string, edgeWriters*edgeSteps)
		for writer := range edgeWriters {
			ready.Add(1)
			done.Add(1)
			go func() {
				defer done.Done()
				wr := rand.New(rand.NewPCG(uint64(seed), uint64(writer+10))) // #nosec G115 -- seed と writer は非負
				ready.Done()
				<-start
				for step := range edgeSteps {
					before, after := pick(wr)
					if before.Ref == after.Ref {
						continue
					}
					if wr.IntN(3) == 0 {
						removed, err := s.Remove(before, after)
						if err != nil {
							failures <- fmt.Sprintf("writer %d: Remove() error = %v", writer, err)
							return
						}
						if removed.Removed {
							mu.Lock()
							removedSome++
							mu.Unlock()
						}
						continue
					}
					note := fmt.Sprintf("w%d-%d", writer, step)
					added, err := s.Add(before, after, note, testNow.Add(time.Duration(step)*time.Minute))
					if err != nil {
						failures <- fmt.Sprintf("writer %d: Add() error = %v", writer, err)
						return
					}
					mu.Lock()
					written[added.Edge.ID] = added.Edge
					mu.Unlock()
				}
			}()
		}
		ready.Wait()
		close(start)
		done.Wait()
		close(failures)
		for msg := range failures {
			t.Fatalf("seed %d: %s", seed, msg)
		}
		if msg := checkEdges(s, written); msg != "" {
			t.Fatalf("seed %d: %s", seed, msg)
		}
	}
}

// 「導かない」と記録した sid → pr の組は、記録と導きのどちらの PR の参照を owner/repo の大文字小文字で綴り変えても、
// 導き直さない (#715)。
func TestAnchor_導かないの記録は綴りの変種のどれからも導きを止める(t *testing.T) {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789-."
	word := func(r *rand.Rand) string {
		b := []byte{"abcdefghijklmnopqrstuvwxyz"[r.IntN(26)]}
		for range r.IntN(6) {
			b = append(b, letters[r.IntN(len(letters))])
		}
		return string(b)
	}
	variant := func(r *rand.Rand, s string) string {
		b := []byte(s)
		for i, c := range b {
			if c >= 'a' && c <= 'z' && r.IntN(2) == 0 {
				b[i] = c - 'a' + 'A'
			}
		}
		return string(b)
	}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		repo, number := word(r)+"/"+word(r), fmt.Sprint(1+r.IntN(999))
		recorded, derived := "pr:"+variant(r, repo)+"#"+number, "pr:"+variant(r, repo)+"#"+number
		s := New(t.TempDir())
		if err := s.Decline("A", recorded); err != nil {
			t.Fatalf("seed %d: Decline(%s) error = %v", seed, recorded, err)
		}
		_, ok, err := s.AnchorAlone("A", "/a", "/a", derived, testNow)
		if err != nil {
			t.Fatalf("seed %d: AnchorAlone(%s) error = %v", seed, derived, err)
		}
		if ok {
			t.Fatalf("seed %d: %s で「導かない」と記録した組を %s から導き直した", seed, recorded, derived)
		}
		// 記録はその組だけを止める。別のセッションからは同じ綴りで導く。
		if _, ok, err := s.AnchorAlone("B", "/b", "/b", derived, testNow); err != nil || !ok {
			t.Fatalf("seed %d: 記録の無いセッション B から %s へ導かなかった (err %v)", seed, derived, err)
		}
	}
}

// pick は端点の組を引く。cwd は /home の下の参照ごとのディレクトリ。
func pick(r *rand.Rand) (Endpoint, Endpoint) {
	ep := func() Endpoint {
		ref := edgeRefs[r.IntN(len(edgeRefs))]
		return Endpoint{Ref: ref, CWD: "/home/" + strings.NewReplacer(":", "-", "/", "-", "#", "-").Replace(ref)}
	}
	return ep(), ep()
}

// checkEdges は全 writer が止まった後の置き場を見て、破れていればその説明を返す。
func checkEdges(s Store, written map[string]Edge) string {
	entries, err := os.ReadDir(s.Dir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Sprintf("ReadDir() error = %v", err)
	}
	edgeFiles := 0
	for _, entry := range entries {
		switch {
		case entry.Name() == lockFile:
		case strings.HasPrefix(entry.Name(), "."):
			return fmt.Sprintf("書きかけの一時ファイルが残った: %s", entry.Name())
		default:
			edgeFiles++
		}
	}
	found, err := s.Find("", "")
	if err != nil {
		return fmt.Sprintf("Find() error = %v", err)
	}
	if len(found) != edgeFiles {
		return fmt.Sprintf("ファイル %d 個のうち Find が返したのは %d 本 (壊れた辺がある)", edgeFiles, len(found))
	}
	pairs := map[[2]string]bool{}
	for _, e := range found {
		pair := [2]string{e.Before.Ref, e.After.Ref}
		switch {
		case pairs[pair]:
			return fmt.Sprintf("参照の組 %v の辺が 2 本ある", pair)
		case e.ID != edgeID(writtenRef(e.Before), writtenRef(e.After)):
			return fmt.Sprintf("辺 %s の id が参照の組から決まる値 %s でない", e.ID, edgeID(writtenRef(e.Before), writtenRef(e.After)))
		case e.Before.Ref == e.After.Ref:
			return fmt.Sprintf("自分自身への辺 %s がある", e.ID)
		case !strings.HasPrefix(e.Note, "w"):
			return fmt.Sprintf("辺 %s の note %q は誰も書いていない", e.ID, e.Note)
		}
		pairs[pair] = true
		if _, ok := written[e.ID]; !ok {
			return fmt.Sprintf("辺 %s (%v) は誰も Add していない", e.ID, pair)
		}
		if msg := checkFind(s, e); msg != "" {
			return msg
		}
	}
	return ""
}

// checkFind は辺 e が、その端点の repo と参照で絞った Find に出て、無関係な参照で絞ると出ないことを見る。
func checkFind(s Store, e Edge) string {
	for _, c := range []struct{ repo, ref string }{{e.Before.Repo, ""}, {e.After.Repo, ""}, {"", e.Before.Ref}, {"", e.After.Ref}, {e.Before.Repo, e.After.Ref}} {
		got, err := s.Find(c.repo, c.ref)
		if err != nil {
			return fmt.Sprintf("Find(%q, %q) error = %v", c.repo, c.ref, err)
		}
		if !containsID(got, e.ID) {
			return fmt.Sprintf("Find(%q, %q) に辺 %s が出ない", c.repo, c.ref, e.ID)
		}
	}
	for _, ref := range edgeRefs {
		if ref == e.Before.Ref || ref == e.After.Ref {
			continue
		}
		got, err := s.Find("", ref)
		if err != nil {
			return fmt.Sprintf("Find(%q) error = %v", ref, err)
		}
		if containsID(got, e.ID) {
			return fmt.Sprintf("端点でない参照 %s で絞った Find に辺 %s が出た", ref, e.ID)
		}
	}
	return ""
}

func containsID(edges []Edge, id string) bool {
	for _, e := range edges {
		if e.ID == id {
			return true
		}
	}
	return false
}
