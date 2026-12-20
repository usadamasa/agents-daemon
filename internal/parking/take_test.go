package parking

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// visible は pane の見えるセッションが ids だけの Panes。
func visible(ids ...string) Panes {
	return func() (map[string]bool, error) {
		out := map[string]bool{}
		for _, id := range ids {
			out[id] = true
		}
		return out, nil
	}
}

func daemonDown() (map[string]bool, error) { return nil, errors.New("daemon が動いていない") }

func takenBy(t *testing.T, s Store, id string) string {
	t.Helper()
	item, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return item.TakenBy
}

// 着手は先に取ったセッションのもので、取った側の pane が無くなったらほかが取り直せる (models/handoff の MemoFix)。
func TestTake(t *testing.T) {
	s := memStore()
	id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID

	item, err := s.Take(id, "A", visible("A", "B"))
	if err != nil || item.TakenBy != "A" || item.Status != StatusOpen {
		t.Fatalf("Take(A) = %+v, %v", item, err)
	}
	if _, err := s.Take(id, "A", visible("A", "B")); err != nil {
		t.Errorf("取ったセッションの取り直しが落ちた: %v", err)
	}
	if _, err := s.Take(id, "B", visible("A", "B")); err == nil || !strings.Contains(err.Error(), "A") {
		t.Errorf("生きている A の着手を B が取った: %v", err)
	}
	if got := takenBy(t, s, id); got != "A" {
		t.Fatalf("断った後の taken_by = %q, want A", got)
	}
	if item, err := s.Take(id, "B", visible("B")); err != nil || item.TakenBy != "B" {
		t.Errorf("終了した A の着手を取り直せない: %+v, %v", item, err)
	}
}

// 生きていても status.json に載らないセッションが着手を取ると、終了したと見なされて取り直される (MemoFixUnseen)。
// daemon が動いていなければ、誰が生きているか分からないので取れない。
func TestTake_paneの見えないセッションとdaemonの無いときは取れない(t *testing.T) {
	s := memStore()
	id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
	if _, err := s.Take(id, "C", visible("A")); err == nil {
		t.Error("pane の見えないセッションが取った")
	}
	if _, err := s.Take(id, "A", daemonDown); err == nil {
		t.Error("daemon が動いていないのに取った")
	}
	if got := takenBy(t, s, id); got != "" {
		t.Errorf("taken_by = %q, want 空", got)
	}
}

func TestTake_openでないメモは取れない(t *testing.T) {
	s := memStore()
	id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
	if _, _, err := s.Set(id, StatusHanded, StatusOpen, ToSession("B")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Take(id, "A", visible("A")); err == nil {
		t.Error("handed のメモに着手した")
	}
}

// 着手を返せるのは取ったセッションだけ。
func TestRelease(t *testing.T) {
	s := memStore()
	id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
	if _, err := s.Take(id, "A", visible("A", "B")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Release(id, "B"); err == nil {
		t.Error("取っていない B が A の着手を返した")
	}
	if item, err := s.Release(id, "A"); err != nil || item.TakenBy != "" || item.Status != StatusOpen {
		t.Errorf("Release(A) = %+v, %v", item, err)
	}
	if _, err := s.Take(id, "B", visible("A", "B")); err != nil {
		t.Errorf("返した後に B が取れない: %v", err)
	}
}

// 生きているほかのセッションが着手したメモは渡さない (MemoFixHand)。着手した本人宛て (直し終えた) と、着手した
// セッションの終了の後は渡せる。
func TestSetUnlessTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		to    string
		panes Panes
		ok    bool
	}{
		{"生きている A の着手を B へ渡す", ToSession("B"), visible("A", "B"), false},
		{"生きている A の着手を新しいセッションへ渡す", ToRepo("/w/r"), visible("A"), false},
		{"A が直し終えた", ToSession("A"), visible("A", "B"), true},
		{"A が終了した", ToSession("B"), visible("B"), true},
		{"A が生きているか分からない", ToSession("B"), daemonDown, false},
	} {
		s := memStore()
		id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
		if _, err := s.Take(id, "A", visible("A")); err != nil {
			t.Fatal(err)
		}
		item, _, err := s.SetUnlessTaken(id, StatusHanded, StatusOpen, c.to, c.panes)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok %v", c.name, err, c.ok)
		}
		if c.ok && (item.Status != StatusHanded || item.TakenBy != "") {
			t.Errorf("%s: 渡したメモに着手が残った: %+v", c.name, item)
		}
		if !c.ok && takenBy(t, s, id) != "A" {
			t.Errorf("%s: 断ったのに着手が変わった", c.name)
		}
	}
}

// 着手の無いメモは、daemon が動いていなくても今までどおり渡せる。
func TestSetUnlessTaken_着手が無ければpaneを見ない(t *testing.T) {
	s := memStore()
	id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
	if _, _, err := s.SetUnlessTaken(id, StatusHanded, StatusOpen, ToSession("B"), daemonDown); err != nil {
		t.Errorf("SetUnlessTaken() error = %v", err)
	}
}

// 着手を持つのは open のメモだけ。status を書き換える操作はどれも着手を消す。
func TestTakenBy_statusを書き換えると消える(t *testing.T) {
	for name, change := range map[string]func(Store, string) error{
		"Set discarded": func(s Store, id string) error { _, _, err := s.Set(id, StatusDiscarded, StatusOpen, ""); return err },
		"Set handed (force)": func(s Store, id string) error {
			_, _, err := s.Set(id, StatusHanded, StatusOpen, ToSession("B"))
			return err
		},
		"Set open (人が着手を外す)": func(s Store, id string) error { _, _, err := s.Set(id, StatusOpen, "", ""); return err },
		"Withdraw":           func(s Store, id string) error { _, err := s.Withdraw(id, "placer"); return err },
		"DiscardBefore":      func(s Store, _ string) error { _, err := s.DiscardBefore(testNow.Add(1)); return err },
	} {
		s := memStore()
		id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
		if _, err := s.Take(id, "A", visible("A")); err != nil {
			t.Fatal(err)
		}
		if err := change(s, id); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := takenBy(t, s, id); got != "" {
			t.Errorf("%s: taken_by = %q, want 空", name, got)
		}
	}
}

// 着手、返却、直し終え、手渡し、セッションの終了が交錯しても、直しているか直し終えた生きているセッションは高々 1 つ
// (models/handoff の OneFixer)。終了は pane の一覧から外れることで表し、外れたセッションは以後動かない。
func TestTake_直すセッションは高々1つ(t *testing.T) {
	const sessions = 4
	var refused, stolen, fixed int
	for seed := range 200 {
		s := memStore()
		id := mustAdd(t, s, testRepo, aside("t"), source("placer", "")).ID
		var mu sync.Mutex // alive と working と counters を守る。Store の lock の外の見張り
		alive := map[string]bool{}
		working := map[string]bool{}
		for i := range sessions {
			alive["s"+strconv.Itoa(i)] = true
		}
		panes := func() (map[string]bool, error) {
			mu.Lock()
			defer mu.Unlock()
			out := map[string]bool{}
			for k, v := range alive {
				if v {
					out[k] = true
				}
			}
			return out, nil
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range sessions {
			wg.Add(1)
			go func() {
				defer wg.Done()
				me := "s" + strconv.Itoa(i)
				r := rand.New(rand.NewPCG(uint64(seed), uint64(i))) // #nosec G115 -- seed と i は非負
				<-start
				for range 4 {
					before, _ := s.Get(id)
					if _, err := s.Take(id, me, panes); err != nil {
						mu.Lock()
						refused++
						mu.Unlock()
						continue
					}
					mu.Lock()
					if before.TakenBy != "" && before.TakenBy != me {
						stolen++
					}
					for other := range working {
						if other != me {
							t.Errorf("seed %d: %s が直している間に %s が着手した", seed, other, me)
						}
					}
					working[me] = true
					mu.Unlock()
					switch r.IntN(3) {
					case 0: // 直し終える
						if _, _, err := s.SetUnlessTaken(id, StatusHanded, StatusOpen, ToSession(me), panes); err != nil {
							t.Errorf("seed %d: 着手した %s が片付けられない: %v", seed, me, err)
						}
						mu.Lock()
						fixed++
						mu.Unlock()
						return
					case 1: // 終了する。途中の直しは残らない
						mu.Lock()
						delete(working, me)
						alive[me] = false
						mu.Unlock()
						return
					default: // やめて返す
						mu.Lock()
						delete(working, me)
						mu.Unlock()
						if _, err := s.Release(id, me); err != nil {
							t.Errorf("seed %d: 着手した %s が返せない: %v", seed, me, err)
						}
					}
				}
			}()
		}
		close(start)
		wg.Wait()
	}
	if refused == 0 || stolen == 0 || fixed == 0 {
		t.Errorf("通らなかった経路がある: 断られた %d、取り直した %d、直し終えた %d", refused, stolen, fixed)
	}
}
