package edge

// 辺の置き場が交錯しても破ってはいけないことを、実物の Store を goroutine で交錯させて確かめる。辺には models/handoff の
// 不変条件は無い (受け渡しに絡まない) ので、ここで見るのは置き場の形: 参照の組ごとにファイルは 1 つで id はその組から
// 決まる、残っている辺は書いた辺のどれかそのもの、Find は端点の一致で絞る。結びつけとの交錯は bind_invariants_test.go。
// seed が固定するのは各 goroutine の手で、交錯はスケジューラが決める。反例が出たらコードを直すか挙動を正当化する。

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/unloggedtest"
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
	unloggedtest.Run(t, storeKeepsOneEdgePerRefPair)
}

func storeKeepsOneEdgePerRefPair(t *testing.T) {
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

// 「導かない」と記録した pr → sid の組は、記録と導きのどちらの PR の参照を owner/repo の大文字小文字で綴り変えても、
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
		if _, err := s.DismissPR(recorded, []string{"A"}); err != nil {
			t.Fatalf("seed %d: DismissPR(%s) error = %v", seed, recorded, err)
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

// nameRefs は辺のファイル名の検査で端点に使う参照。PR は Anchor が導く形にも使う。
var nameRefs = []string{"session:a", "session:b", "issue:usadamasa/agents-daemon#1", "pr:usadamasa/agents-daemon#5", "pr:Usadamasa/agents-daemon#5", "task:s1/2", "sid:s2"}

// Add、Remove、Bind、Anchor、Unanchor をどの順に重ねても、辺のファイルの名前は中身の id で、id は書いたときの参照の組から
// 決まる。残った辺は書いたときの参照の組の Remove で消える。
func TestStore_辺のファイル名は中身のidと一致する(t *testing.T) {
	unloggedtest.Run(t, storeFileNameMatchesEdgeID)
}

func storeFileNameMatchesEdgeID(t *testing.T) {
	sessions := map[string]string{"a": "s3", "b": "s4"}
	bound := 0
	defer func() {
		if bound == 0 {
			t.Errorf("Bind が一度も端点を結びつけなかった (入力の生成を見直す)")
		}
	}()
	for seed := range 40 {
		r := rand.New(rand.NewPCG(uint64(seed), 21)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		var ops []string
		for step := range 4 + r.IntN(8) {
			ref := func() Endpoint {
				x := nameRefs[r.IntN(len(nameRefs))]
				return Endpoint{Ref: x, CWD: "/w"}
			}
			now := testNow.Add(time.Duration(step) * time.Minute)
			switch r.IntN(5) {
			case 0, 1:
				before, after := ref(), ref()
				ops = append(ops, "add "+before.Ref+" "+after.Ref)
				_, _ = s.Add(before, after, "n", now)
			case 2:
				before, after := ref(), ref()
				ops = append(ops, "rm "+before.Ref+" "+after.Ref)
				_, _ = s.Remove(before, after)
			case 3:
				ops = append(ops, "bind")
				got, err := s.Bind(func(name string, _ time.Time) (string, bool) { id, ok := sessions[name]; return id, ok })
				if err != nil {
					t.Fatalf("seed %d (%v): Bind() error = %v", seed, ops, err)
				}
				bound += len(got)
			default:
				pr := nameRefs[3+r.IntN(2)]
				ops = append(ops, "anchor "+pr)
				if _, _, err := s.AnchorAlone([]string{"s2", "s3"}[r.IntN(2)], "/w", "/w", pr, now); err != nil {
					t.Fatalf("seed %d (%v): AnchorAlone() error = %v", seed, ops, err)
				}
				if _, err := s.Unanchor(); err != nil {
					t.Fatalf("seed %d (%v): Unanchor() error = %v", seed, ops, err)
				}
			}
		}
		entries, err := os.ReadDir(s.Dir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
				continue
			}
			e, ok := readEdge(filepath.Join(s.Dir, name))
			if !ok {
				t.Fatalf("seed %d (%v): 辺のファイル %s を読めない", seed, ops, name)
			}
			if name != e.ID+".json" {
				t.Fatalf("seed %d (%v): ファイル %s の中身の id は %s", seed, ops, name, e.ID)
			}
			if want := edgeID(writtenRef(e.Before), writtenRef(e.After)); e.ID != want {
				t.Fatalf("seed %d (%v): 辺 %s の id が書いたときの参照の組から決まる値 %s でない", seed, ops, e.ID, want)
			}
		}
		found, err := s.Find("", "")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range found {
			removed, err := s.Remove(Endpoint{Ref: writtenRef(e.Before), CWD: "/w"}, Endpoint{Ref: writtenRef(e.After), CWD: "/w"})
			if err != nil || !removed.Removed {
				t.Fatalf("seed %d (%v): 書いたときの参照の組で辺 %s を消せない: %+v, %v", seed, ops, e.ID, removed, err)
			}
		}
		if left, _ := s.Find("", ""); len(left) != 0 {
			t.Fatalf("seed %d (%v): 全部の辺を消した後に %d 本残った", seed, ops, len(left))
		}
	}
}

// Remove がエラー無しで返った参照の組の辺は、ファイル名と中身の id が食い違っていても、その後の Find に出ない。
func TestRemove_成功で返った組の辺はFindに残らない(t *testing.T) {
	before, after := "issue:usadamasa/agents-daemon#1", "sid:s2"
	s := New(t.TempDir())
	e := Edge{ID: edgeID(before, after), Before: Endpoint{Ref: before, CWD: "/w", Repo: "/w"}, After: Endpoint{Ref: after, CWD: "/w", Repo: "/w"}, CreatedAt: testNow}
	if err := statefile.WriteJSONAtomic(filepath.Join(s.Dir, "x.json"), ".edge.*", e); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove(Endpoint{Ref: before, CWD: "/w"}, Endpoint{Ref: after, CWD: "/w"}); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if left, _ := s.Find("", ""); len(left) != 0 {
		t.Fatalf("Remove が成功で返った組 %s → %s の辺が残った: %+v", before, after, left)
	}
}

// unanchorRefs は Unanchor の検査で端点に使う参照。pr → sid と同じセッション → pr を組めば輪になる。
var unanchorRefs = []string{"sid:A", "sid:B", "pr:o/r#1", "pr:o/r#2", "task:A/1", "task:B/1"}

// 人が書いた辺と導いた辺をどう混ぜても、Unanchor は人が書いた辺 (導いた印の無い辺) を消さず、消すのは導いた、after が
// sid: の辺だけ。
func TestUnanchor_人が書いた辺は消さない(t *testing.T) {
	humanLoops, unanchored := 0, 0
	defer func() {
		if humanLoops == 0 || unanchored == 0 {
			t.Errorf("人が書いた輪 %d 回、導いた辺の消去 %d 回 (どちらも 1 回以上要る。入力の生成を見直す)", humanLoops, unanchored)
		}
	}()
	for seed := range 25 {
		r := rand.New(rand.NewPCG(uint64(seed), 7)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		var ops []string
		for step := range 3 + r.IntN(6) {
			now := testNow.Add(time.Duration(step) * time.Minute)
			if r.IntN(3) == 0 {
				sessionID, pr := []string{"A", "B"}[r.IntN(2)], unanchorRefs[2+r.IntN(2)]
				ops = append(ops, "anchor "+sessionID+" "+pr)
				if _, _, err := s.AnchorAlone(sessionID, "/w", "/w", pr, now); err != nil {
					t.Fatalf("seed %d (%v): AnchorAlone() error = %v", seed, ops, err)
				}
				continue
			}
			before, after := unanchorRefs[r.IntN(len(unanchorRefs))], unanchorRefs[r.IntN(len(unanchorRefs))]
			if before == after {
				continue
			}
			ops = append(ops, "add "+before+" "+after)
			_, _ = s.Add(Endpoint{Ref: before, CWD: "/w"}, Endpoint{Ref: after, CWD: "/w"}, "人", now)
		}
		prior, err := s.Find("", "")
		if err != nil {
			t.Fatal(err)
		}
		precedes := map[[2]string]bool{}
		for _, e := range prior {
			precedes[[2]string{owner(e.Before.Ref), e.After.Ref}] = true
		}
		for _, e := range prior {
			if id, ok := strings.CutPrefix(e.After.Ref, "sid:"); ok && !e.Derived && precedes[[2]string{id, e.Before.Ref}] {
				humanLoops++
			}
		}
		removed, err := s.Unanchor()
		if err != nil {
			t.Fatalf("seed %d (%v): Unanchor() error = %v", seed, ops, err)
		}
		unanchored += len(removed)
		for _, e := range removed {
			if !e.Derived || !strings.HasPrefix(e.After.Ref, "sid:") {
				t.Fatalf("seed %d (%v): 導いた → sid: の辺でない %s → %s (derived %v) を消した", seed, ops, e.Before.Ref, e.After.Ref, e.Derived)
			}
		}
		left, err := s.Find("", "")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range prior {
			if !e.Derived && !containsID(left, e.ID) {
				t.Fatalf("seed %d (%v): 人が書いた辺 %s → %s を消した", seed, ops, e.Before.Ref, e.After.Ref)
			}
		}
	}
}

// anchorPRs は同じ PR の owner/repo の綴りの変種。anchorOthers は人が書く辺のもう一方の端点。
var (
	anchorPRs    = []string{"pr:o/r#1", "pr:O/r#1", "pr:o/R#1", "pr:O/R#1"}
	anchorOthers = []string{"task:H/1", "issue:o/r#2", "session:peer", "task:A/2", "sid:A"}
)

// 人が書く辺をどの綴りで重ねても、Anchor(A, P) が書くのは P が辺の端点にあり、P から導いた辺も、A (sid:A か A の
// タスク) → P の辺も無いときだけ。参照は owner/repo の大文字小文字を区別せずに比べる。
func TestAnchor_導く条件は綴りに依らない(t *testing.T) {
	anchored, refused := 0, 0
	defer func() {
		if anchored == 0 || refused == 0 {
			t.Errorf("導いた回 %d、導かなかった回 %d (どちらも 1 回以上要る。入力の生成を見直す)", anchored, refused)
		}
	}()
	for seed := range 40 {
		r := rand.New(rand.NewPCG(uint64(seed), 6)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		var ops []string
		for step := range 3 + r.IntN(6) {
			now := testNow.Add(time.Duration(step) * time.Minute)
			pr := anchorPRs[r.IntN(len(anchorPRs))]
			other := anchorOthers[r.IntN(len(anchorOthers))]
			before, after := pr, other
			if r.IntN(2) == 0 {
				before, after = other, pr
			}
			if after == "sid:A" {
				// pr → sid:A を人が消すと「導かない」の記録が残り、書くと導いた印を付け直す。その組の性質は別の検査が
				// 持つので、ここでは書かない。
				continue
			}
			switch r.IntN(3) {
			case 0:
				ops = append(ops, "add "+before+" "+after)
				_, _ = s.Add(Endpoint{Ref: before, CWD: "/w"}, Endpoint{Ref: after, CWD: "/w"}, "人", now)
			case 1:
				ops = append(ops, "rm "+before+" "+after)
				_, _ = s.Remove(Endpoint{Ref: before, CWD: "/w"}, Endpoint{Ref: after, CWD: "/w"})
			default:
				prior, err := s.Find("", "")
				if err != nil {
					t.Fatal(err)
				}
				onEdge, derived, loop := false, false, false
				for _, e := range prior {
					onEdge = onEdge || strings.EqualFold(e.Before.Ref, pr) || strings.EqualFold(e.After.Ref, pr)
					derived = derived || (e.Derived && strings.EqualFold(e.Before.Ref, pr))
					loop = loop || (strings.EqualFold(e.After.Ref, pr) && owner(e.Before.Ref) == "A")
				}
				want := onEdge && !derived && !loop
				ops = append(ops, "anchor "+pr)
				_, ok, err := s.Anchor("A", "/w", "/w", pr, now)
				if err != nil {
					t.Fatalf("seed %d (%v): Anchor() error = %v", seed, ops, err)
				}
				if ok != want {
					t.Fatalf("seed %d (%v): Anchor(A, %s) が書いたか %v (書くべきか %v。端点に有るか %v、導いた辺が有るか %v、輪になるか %v)", seed, ops, pr, ok, want, onEdge, derived, loop)
				}
				if ok {
					anchored++
				} else {
					refused++
				}
			}
		}
	}
}

// pruneRefs は掃除の検査で辺の端点に使う参照。
var pruneRefs = []string{"sid:a", "sid:b", "task:a/1", "task:c/1", "pr:o/r#1", "issue:o/r#2"}

// Touch と Prune をどう重ねても、Prune は最後の更新から Retention 以上経ったファイルだけを消し、ロックは消さない。
// Touch は当てた辺の mtime だけを進め、ファイルの中身を変えない。
func TestPrune_消えるのは保持期間を過ぎたファイルだけでTouchは中身を変えない(t *testing.T) {
	unloggedtest.Run(t, pruneRemovesOnlyExpiredFiles)
}

func pruneRemovesOnlyExpiredFiles(t *testing.T) {
	ages := []time.Duration{0, Retention - time.Second, Retention, Retention + time.Second}
	type file struct {
		name    string
		edge    *Edge
		content []byte
		mtime   time.Time
	}
	pruned := 0
	defer func() {
		if pruned == 0 {
			t.Errorf("Prune が一度もファイルを消さなかった (入力の生成を見直す)")
		}
	}()
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 11)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		if err := os.MkdirAll(s.Dir, 0o750); err != nil {
			t.Fatal(err)
		}
		now := testNow
		files := map[string]*file{}
		place := func(name string, e *Edge, content []byte) {
			path := filepath.Join(s.Dir, name)
			if e != nil {
				if err := write(s.Dir, *e); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- テストの一時ディレクトリ配下
			if err != nil {
				t.Fatal(err)
			}
			mtime := now.Add(-ages[r.IntN(len(ages))])
			if err := os.Chtimes(path, mtime, mtime); err != nil {
				t.Fatal(err)
			}
			files[name] = &file{name: name, edge: e, content: data, mtime: mtime}
		}
		for range 1 + r.IntN(5) {
			before, after := pruneRefs[r.IntN(len(pruneRefs))], pruneRefs[r.IntN(len(pruneRefs))]
			if before == after {
				continue
			}
			e := &Edge{ID: edgeID(before, after), Before: Endpoint{Ref: before, CWD: "/w"}, After: Endpoint{Ref: after, CWD: "/w"}, CreatedAt: now}
			place(e.ID+".json", e, nil)
		}
		place(edgeID("pr:o/r#1", "sid:a")+declineExt, nil, []byte("pr:o/r#1 sid:a\n"))
		place(".edge.123", nil, []byte("{"))
		place(lockFile, nil, nil)
		var ops []string
		for range 1 + r.IntN(4) {
			now = now.Add([]time.Duration{0, time.Second, time.Hour}[r.IntN(3)])
			switch r.IntN(3) {
			case 0:
				ids := []string{[]string{"a", "b", "c"}[r.IntN(3)]}
				ops = append(ops, fmt.Sprintf("touch-sessions %v", ids))
				if err := s.TouchSessions(ids, now); err != nil {
					t.Fatal(err)
				}
				for _, f := range files {
					if f.edge == nil {
						continue
					}
					for _, end := range []string{f.edge.Before.Ref, f.edge.After.Ref} {
						if end == "sid:"+ids[0] || strings.HasPrefix(end, "task:"+ids[0]+"/") {
							f.mtime = now
						}
					}
				}
			case 1:
				refs := map[string]bool{pruneRefs[r.IntN(len(pruneRefs))]: true}
				ops = append(ops, fmt.Sprintf("touch-before %v", refs))
				if err := s.TouchBefore(refs, now); err != nil {
					t.Fatal(err)
				}
				for _, f := range files {
					if f.edge != nil && refs[f.edge.Before.Ref] {
						f.mtime = now
					}
				}
			default:
				ops = append(ops, "prune")
				removed, err := s.Prune(now)
				if err != nil {
					t.Fatal(err)
				}
				want := 0
				for name, f := range files {
					if name != lockFile && now.Sub(f.mtime) >= Retention {
						delete(files, name)
						want++
					}
				}
				pruned += removed
				if removed != want {
					t.Fatalf("seed %d (%v): Prune() が消した数 %d、保持期間を過ぎたファイル %d", seed, ops, removed, want)
				}
			}
		}
		entries, err := os.ReadDir(s.Dir)
		if err != nil {
			t.Fatal(err)
		}
		left := map[string]bool{}
		for _, entry := range entries {
			left[entry.Name()] = true
			if files[entry.Name()] == nil {
				t.Fatalf("seed %d (%v): 消えるはずの %s が残った", seed, ops, entry.Name())
			}
		}
		for name, f := range files {
			if !left[name] {
				t.Fatalf("seed %d (%v): 保持期間内の %s が消えた", seed, ops, name)
			}
			path := filepath.Join(s.Dir, name)
			data, err := os.ReadFile(path) // #nosec G304 -- テストの一時ディレクトリ配下
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != string(f.content) {
				t.Fatalf("seed %d (%v): %s の中身が変わった", seed, ops, name)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if name != lockFile && !info.ModTime().Equal(f.mtime) {
				t.Fatalf("seed %d (%v): %s の mtime が %v (期待 %v)", seed, ops, name, info.ModTime(), f.mtime)
			}
		}
	}
}

func containsID(edges []Edge, id string) bool {
	for _, e := range edges {
		if e.ID == id {
			return true
		}
	}
	return false
}
