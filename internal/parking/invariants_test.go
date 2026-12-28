package parking

// メモの受け渡しの不変条件 (models/handoff の Handoff.tla) を、実物の Store を goroutine で交錯させて確かめる。
// 個々のテストが 1 場面ずつ固定するのに対し、ここでは「どの操作者がどの順で取っても、送っても、捨てても破ってはいけないこと」を
// 書く。操作者 (コードでは mod) は依存図を開いて取る・捨てるを押す 1 つの手で、今はアプリの park hand と park discard。
// seed が固定するのは各操作者の選択 (どのメモを、取るか捨てるか、届くか) で、goroutine の交錯はスケジューラが決める。
// 全操作者が同じ依存図 (open) を読み終えてから一斉に取りに行かせ、取り合いを毎回起こす。取るときは宛先を同じ Set で書き、
// 宛先がメモの status と届いた先に合っていること (HandedHasDestination ほか) も見る。
// 反例が出たら seed と操作者の番号を出す。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

const (
	handoffTraces      = 100
	handoffMaxAttempts = 3 // Handoff.cfg の MaxAttempts に合わせる
)

// handoffOutcome は取った後に起きること (Handoff.tla の Send / Spawn / Revert の枝)。
type handoffOutcome int

const (
	outcomeDelivered    handoffOutcome = iota // Send が届いた、または spawn で claude が前景になった
	outcomeSpawnTimeout                       // spawn で待ち切れた。pane は残るので戻さない
	outcomeReverted                           // 届かず、open に戻した
	outcomeRevertFailed                       // 届かず、戻しのプロセスも失敗した (handed のまま残る)
)

var handoffOutcomeNames = map[handoffOutcome]string{
	outcomeDelivered: "delivered", outcomeSpawnTimeout: "spawn-timeout", outcomeReverted: "reverted", outcomeRevertFailed: "revert-failed",
}

// memoCounts はメモ 1 つについて、テストの側で数えるもの (Handoff.tla の deliveries / sessions / deliveredTo)。
type memoCounts struct {
	deliveries atomic.Int32
	sessions   atomic.Int32
	mu         sync.Mutex
	// deliveredTo はメモが届いた宛先 (取ったときに --to で渡した値)。届いていなければ空。
	deliveredTo string
}

func (c *memoCounts) deliver(to string) {
	c.deliveries.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deliveredTo = to
}

func (c *memoCounts) delivered() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deliveredTo
}

// claimHolder は今メモを取っている mod。取れるのは 1 つの mod だけ (Claim の排他) を、ロックの外から見張る。
type claimHolder struct {
	mu     sync.Mutex
	holder map[string]int
}

// acquire は mod がメモ id を取った直後に呼ぶ。別の mod が取っていればその番号を返す。
func (h *claimHolder) acquire(id string, mod int) (int, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if other, held := h.holder[id]; held {
		return other, false
	}
	h.holder[id] = mod
	return 0, true
}

// release は revert (メモを open に戻す) を走らせ、戻せたら取っている印を外す。戻しと印の解除を同じロックの中で行うのは、
// 戻した直後にほかの mod が取ったとき、その acquire が印の解除より先に走って排他の破れと誤って数えないため。
func (h *claimHolder) release(id string, revert func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := revert(); err != nil {
		return err
	}
	delete(h.holder, id)
	return nil
}

func (h *claimHolder) held(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.holder[id]
	return ok
}

// handoffReached は乱択が通った経路。通っていなければ性質は何も確かめていない。
type handoffReached struct {
	mu       sync.Mutex
	outcomes map[handoffOutcome]int
	// claimLost は取りに行ったが先に取られていた (捨てられていた) 回数。0 なら取り合いが一度も起きていない。
	claimLost int
	discarded int
}

func (c *handoffReached) outcome(o handoffOutcome) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.outcomes[o]++
}

func (c *handoffReached) lost() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.claimLost++
}

func (c *handoffReached) discard() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.discarded++
}

func TestHandoff_不変条件を乱択の交錯で破らない(t *testing.T) {
	reached := &handoffReached{outcomes: map[handoffOutcome]int{}}
	defer func() {
		for o, name := range handoffOutcomeNames {
			if reached.outcomes[o] == 0 {
				t.Errorf("%s の経路を一度も通らなかった (入力の生成を見直す)", name)
			}
		}
		if reached.claimLost == 0 {
			t.Errorf("取り合いが一度も起きなかった (barrier を見直す)")
		}
		if reached.discarded == 0 {
			t.Errorf("Discard を一度も通らなかった")
		}
	}()
	for seed := range handoffTraces {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		s := memStore()
		memos := make([]string, 1+r.IntN(3))
		for i := range memos {
			memos[i] = mustAdd(t, s, testRepo, aside("メモ "+strconv.Itoa(i)), source("s1", "")).ID
		}
		counts := map[string]*memoCounts{}
		for _, id := range memos {
			counts[id] = &memoCounts{}
		}
		holder := &claimHolder{holder: map[string]int{}}
		mods := 2 + r.IntN(3)
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		failures := make(chan string, mods*handoffMaxAttempts)
		for mod := range mods {
			ready.Add(1)
			done.Add(1)
			go func() {
				defer done.Done()
				m := handoffMod{s: s, r: rand.New(rand.NewPCG(uint64(seed), uint64(mod+1))), mod: mod, memos: memos, counts: counts, holder: holder, reached: reached} // #nosec G115 -- seed と mod は非負
				m.run(func() { ready.Done(); <-start }, failures)
			}()
		}
		ready.Wait()
		close(start)
		done.Wait()
		close(failures)
		for msg := range failures {
			t.Fatalf("seed %d: %s", seed, msg)
		}
		for _, id := range memos {
			item, ok := s.readItem(filepath.Join(s.Dir, id+".json"))
			if !ok {
				t.Fatalf("seed %d: メモ %s を読めない", seed, id)
			}
			c := counts[id]
			if msg := checkHandoff(item, c, holder.held(id)); msg != "" {
				t.Fatalf("seed %d memo %s: %s\n  status=%s deliveries=%d sessions=%d", seed, id, msg, item.Status, c.deliveries.Load(), c.sessions.Load())
			}
		}
	}
}

// 同じメモを置き直す列がどんな順でも、置いた (session、task、detail) の組はどれも sources から読み戻せる。
// detail は source の detail か、source の detail が空ならメモの detail (c635571、#147)。
func TestAdd_置き直した組はどれもsourcesに残る(t *testing.T) {
	titles := []string{"同じ メモ", "同じメモ", " 同じ  メモ ", "同じ メモ"}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		s := memStore()
		type placement struct{ session, task, detail string }
		var placed []placement
		for range 1 + r.IntN(8) {
			p := placement{"s" + strconv.Itoa(r.IntN(3)), []string{"", "1", "2"}[r.IntN(3)], "detail " + strconv.Itoa(r.IntN(3))}
			e := aside(titles[r.IntN(len(titles))])
			e.Detail = p.detail
			mustAdd(t, s, testRepo, e, source(p.session, p.task))
			placed = append(placed, p)
		}
		items := s.readDir(s.Dir)
		if len(items) != 1 {
			t.Fatalf("seed %d: 同じ題の置き直し %v でメモが %d 個になった", seed, placed, len(items))
		}
		item := items[0]
		for _, p := range placed {
			if !slices.ContainsFunc(item.Sources, func(src Source) bool {
				detail := src.Detail
				if detail == "" {
					detail = item.Detail
				}
				return src.SessionID == p.session && src.TaskID == p.task && detail == p.detail
			}) {
				t.Fatalf("seed %d: 置いた %+v が sources %+v (メモの detail %q) に無い\n  置いた列: %+v", seed, p, item.Sources, item.Detail, placed)
			}
		}
	}
}

// Set の呼び方 (from を付けるか、どの status から) がどう並んでも、handed へ書き換わるのは open のメモだけで、
// 渡した後のメモの宛先が別の宛先に書き換わらない。
func TestSet_handedへ移るのはopenのメモだけ(t *testing.T) {
	statuses := []string{StatusOpen, StatusHanded, StatusDiscarded}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 14)) // #nosec G115 -- seed は非負
		s := memStore()
		id := mustAdd(t, s, testRepo, aside("メモ"), source("s1", "")).ID
		var calls []string
		// 渡した後のメモへ from を付けずに別の宛先で打つ形を、乱択の列とは別に必ず通す。
		fixed := [][3]string{{StatusHanded, StatusOpen, ToSession("a")}, {StatusHanded, "", ToSession("b")}}
		for i := range 2 + r.IntN(6) {
			var status, from, to string
			if seed == 0 && i < len(fixed) {
				status, from, to = fixed[i][0], fixed[i][1], fixed[i][2]
			} else {
				status = statuses[r.IntN(len(statuses))]
				from = []string{"", StatusOpen, StatusHanded}[r.IntN(3)]
				if status == StatusHanded {
					to = ToSession([]string{"a", "b", "c"}[r.IntN(3)])
				}
			}
			calls = append(calls, fmt.Sprintf("set %s from=%q to=%q", status, from, to))
			item, before, err := s.Set(id, status, from, to)
			if err != nil {
				continue
			}
			if item.Status == StatusHanded && before != StatusOpen {
				t.Fatalf("seed %d: %s のメモが handed (宛先 %s) に書き換わった\n  列: %v", seed, before, item.HandedTo, calls)
			}
		}
	}
}

// 終了の確認を通った後に、同じ session ID のセッション (resume) が記録を書いたら、Adopt と AdoptWork はその記録を
// 消さない。確かめた終了より後の書き込みは、生きているセッションのもの。
func TestAdopt_終了の確認の後に書かれた記録を消さない(t *testing.T) {
	const sessionID = "S"
	at := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)
	t.Run("Adopt", func(t *testing.T) {
		fsys := statefsmem.New()
		tasks := tasklog.NewFS(fsys, "/state")
		task := record.Task{ID: "1", SessionID: sessionID, Subject: "残ったタスク", Status: "pending", CWD: "/w", Repo: "/w", UpdatedAt: at}
		if err := statefile.WriteJSONAtomic(fsys, filepath.Join(tasks.Dir, sessionID, "1.json"), ".task.*", task); err != nil {
			t.Fatal(err)
		}
		resumed := `{"session_id":"S","cwd":"/w","hook_event_name":"PostToolUse","tool_name":"TaskUpdate","tool_input":{"taskId":"1","status":"in_progress"},"tool_response":{"success":true}}`
		exited := func(string, time.Time) error {
			_, err := tasks.Ingest([]byte(resumed), at.Add(time.Minute))
			return err
		}
		if _, err := memStoreOn(fsys).Adopt(sessionID, "1", tasks, exited, at.Add(time.Minute)); err != nil {
			t.Fatalf("Adopt() error = %v", err)
		}
		if got, ok := tasks.Get(sessionID, "1"); !ok || got.Status != "in_progress" {
			t.Fatalf("終了の確認の後に resume が書いたタスクの記録が消えた (%+v, %v)", got, ok)
		}
	})
	t.Run("AdoptWork", func(t *testing.T) {
		fsys := statefsmem.New()
		works := worklog.NewFS(fsys, "/state")
		rec := worklog.Record{SessionID: sessionID, CWD: "/w", Repo: "/w", Subject: "作業", Origin: worklog.OriginPrompt, Turns: 1, StartedAt: at, UpdatedAt: at}
		if err := statefile.WriteJSONAtomic(fsys, filepath.Join(works.Dir, sessionID+".json"), ".work.*", rec); err != nil {
			t.Fatal(err)
		}
		resumed := `{"session_id":"S","cwd":"/w","hook_event_name":"UserPromptSubmit","prompt":"続き"}`
		exited := func(string, time.Time) error {
			_, err := works.Ingest([]byte(resumed), at.Add(time.Minute))
			return err
		}
		if _, err := memStoreOn(fsys).AdoptWork(sessionID, works, exited, at.Add(time.Minute)); err != nil {
			t.Fatalf("AdoptWork() error = %v", err)
		}
		if got, ok := works.Get(sessionID); !ok || got.Turns != 2 {
			t.Fatalf("終了の確認の後に resume が書いた作業の記録が消えた (%+v, %v)", got, ok)
		}
	})
}

// openKeysUnique は open のメモの (repo、正規化した title) が一意かを見て、重なった鍵を返す。
func openKeysUnique(items []Item) string {
	seen := map[[2]string]string{}
	for _, it := range items {
		if it.Status != StatusOpen {
			continue
		}
		key := [2]string{it.Repo, normalize(it.Title)}
		if other, ok := seen[key]; ok {
			return fmt.Sprintf("open のメモ %s と %s が同じ鍵 %v を持つ", other, it.ID, key)
		}
		seen[key] = it.ID
	}
	return ""
}

// 並行の add に Set (捨てる、取る)、Withdraw、DiscardBefore が混ざっても、open のメモの (repo、正規化した title) は
// どの時点でも一意。
func TestAdd_並行に置いても同じ鍵のopenのメモは1つ(t *testing.T) {
	titles := []string{"同じ メモ", " 同じ  メモ ", "別のメモ"}
	repos := []string{testRepo, "/src/other"}
	for seed := range 40 {
		s := memStore()
		failures := make(chan string, 64)
		var wg sync.WaitGroup
		start := make(chan struct{})
		stop := make(chan struct{})
		for w := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := rand.New(rand.NewPCG(uint64(seed), uint64(w+1))) // #nosec G115 -- seed と w は非負
				<-start
				for range 6 {
					session := "s" + strconv.Itoa(r.IntN(2))
					switch op := r.IntN(6); {
					case op < 3:
						if _, err := s.add(repos[r.IntN(len(repos))], aside(titles[r.IntN(len(titles))]), OriginPlaced, Source{SessionID: session, CWD: testRepo, At: testNow.Add(-time.Duration(r.IntN(60)) * 24 * time.Hour)}); err != nil {
							failures <- fmt.Sprintf("add() error = %v", err)
							return
						}
					case op == 3:
						open, _ := s.Find("", StatusOpen)
						if len(open) > 0 {
							it := open[r.IntN(len(open))]
							if r.IntN(2) == 0 {
								_, _, _ = s.Set(it.ID, StatusDiscarded, StatusOpen, "")
							} else {
								_, _, _ = s.Set(it.ID, StatusHanded, StatusOpen, ToSession("S"))
							}
						}
					case op == 4:
						open, _ := s.Find("", StatusOpen)
						if len(open) > 0 {
							_, _ = s.Withdraw(open[r.IntN(len(open))].ID, session)
						}
					default:
						if _, err := s.DiscardBefore(testNow.Add(-30 * 24 * time.Hour)); err != nil {
							failures <- fmt.Sprintf("DiscardBefore() error = %v", err)
							return
						}
					}
				}
			}()
		}
		watched := make(chan struct{})
		go func() {
			defer close(watched)
			for {
				select {
				case <-stop:
					return
				default:
				}
				if msg := openKeysUnique(s.readDir(s.Dir)); msg != "" {
					failures <- "途中の読み: " + msg
					return
				}
			}
		}()
		close(start)
		wg.Wait()
		close(stop)
		<-watched
		close(failures)
		for msg := range failures {
			t.Fatalf("seed %d: %s", seed, msg)
		}
		if msg := openKeysUnique(s.readDir(s.Dir)); msg != "" {
			t.Fatalf("seed %d: %s", seed, msg)
		}
	}
}

// Withdraw が通るのは、メモが open で、sources のセッションが全部呼び手のときだけ。通らなければメモは書き換わらず、
// 通れば discarded になる。
func TestWithdraw_通るのは呼び手だけが置いたopenのメモだけ(t *testing.T) {
	sessions := []string{"s1", "s2"}
	statuses := []string{StatusOpen, StatusHanded, StatusDiscarded}
	withdrawn := 0
	defer func() {
		if withdrawn == 0 {
			t.Errorf("Withdraw が一度も通らなかった (入力の生成を見直す)")
		}
	}()
	for seed := range 150 {
		r := rand.New(rand.NewPCG(uint64(seed), 18)) // #nosec G115 -- seed は非負
		s := memStore()
		var placers []string
		var id string
		for range 1 + r.IntN(3) {
			p := sessions[r.IntN(len(sessions))]
			placers = append(placers, p)
			id = mustAdd(t, s, testRepo, aside("メモ"), source(p, "")).ID
		}
		status := statuses[r.IntN(len(statuses))]
		to := ""
		if status == StatusHanded {
			to = ToSession("S9")
		}
		if _, _, err := s.Set(id, status, "", to); err != nil {
			t.Fatal(err)
		}
		caller := sessions[r.IntN(len(sessions))]
		onlyCaller := true
		for _, p := range placers {
			onlyCaller = onlyCaller && p == caller
		}
		want := status == StatusOpen && onlyCaller
		_, err := s.Withdraw(id, caller)
		got, gerr := s.Get(id)
		if gerr != nil {
			t.Fatal(gerr)
		}
		if (err == nil) != want {
			t.Fatalf("seed %d: 置いた %v、status %s、呼び手 %s で Withdraw の error = %v (通るべきか %v)", seed, placers, status, caller, err, want)
		}
		wantStatus := status
		if want {
			wantStatus = StatusDiscarded
			withdrawn++
		}
		if got.Status != wantStatus {
			t.Fatalf("seed %d: 置いた %v、status %s、呼び手 %s で Withdraw の後の status が %s (期待 %s)", seed, placers, status, caller, got.Status, wantStatus)
		}
	}
}

// DiscardBefore と取る操作 (Set(handed, from=open)) がどう交錯しても、取れたメモは discarded にならず、
// DiscardBefore が捨てたメモは取れていない。初めから handed や discarded のメモには触れない。
//
// 取る操作を DiscardBefore の前・同時・後のどれで動かすかは、メモごとにテストの乱数で決める。同時だけにすると
// 順がスケジューラ任せになり、-race 無しでは片方が先に全部終わって、取れた回数か捨てた回数が 0 のままになる (#874)。
// 前に取ったメモは必ず取れ、後に回した open のメモは必ず捨てられるので、両方が起きることは seed だけで決まる。
func TestDiscardBefore_取ったメモを捨てない(t *testing.T) {
	old := testNow.Add(-40 * 24 * time.Hour)
	cutoff := testNow.Add(-30 * 24 * time.Hour)
	statuses := []string{StatusOpen, StatusOpen, StatusHanded, StatusDiscarded}
	claimedSome, discardedSome := 0, 0
	defer func() {
		if claimedSome == 0 || discardedSome == 0 {
			t.Errorf("取れた回数 %d、捨てた回数 %d (どちらも 1 回以上要る。入力の生成を見直す)", claimedSome, discardedSome)
		}
	}()
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 19)) // #nosec G115 -- seed は非負
		s := memStore()
		initial := map[string]string{}
		var ids []string
		for i := range 2 + r.IntN(4) {
			id := mustAdd(t, s, testRepo, aside("メモ "+strconv.Itoa(i)), Source{SessionID: "s1", CWD: testRepo, At: old}).ID
			st := statuses[r.IntN(len(statuses))]
			to := ""
			if st == StatusHanded {
				to = ToSession("S0")
			}
			if _, _, err := s.Set(id, st, "", to); err != nil {
				t.Fatal(err)
			}
			initial[id] = st
			ids = append(ids, id)
		}
		const (
			beforeDiscard = iota
			duringDiscard
			afterDiscard
			phases
		)
		var claimed sync.Map
		claim := func(i int, id string) {
			if _, _, err := s.Set(id, StatusHanded, StatusOpen, ToSession("S"+strconv.Itoa(i+1))); err == nil {
				claimed.Store(id, true)
			}
		}
		phase := make([]int, len(ids))
		for i := range ids {
			phase[i] = r.IntN(phases)
		}
		for i, id := range ids {
			if phase[i] == beforeDiscard {
				claim(i, id)
			}
		}
		var discarded []Item
		var discardErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, id := range ids {
			if phase[i] != duringDiscard {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				claim(i, id)
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			discarded, discardErr = s.DiscardBefore(cutoff)
		}()
		close(start)
		wg.Wait()
		for i, id := range ids {
			if phase[i] == afterDiscard {
				claim(i, id)
			}
		}
		if discardErr != nil {
			t.Fatal(discardErr)
		}
		gone := map[string]bool{}
		for _, it := range discarded {
			gone[it.ID] = true
			discardedSome++
			if initial[it.ID] != StatusOpen {
				t.Fatalf("seed %d: 初めから %s のメモ %s を DiscardBefore が捨てた", seed, initial[it.ID], it.ID)
			}
			if _, ok := claimed.Load(it.ID); ok {
				t.Fatalf("seed %d: 取れたメモ %s を DiscardBefore も捨てた", seed, it.ID)
			}
		}
		for _, id := range ids {
			got, err := s.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			_, wasClaimed := claimed.Load(id)
			switch {
			case wasClaimed:
				claimedSome++
				if got.Status != StatusHanded {
					t.Fatalf("seed %d: 取れたメモ %s の status が %s (gone %v)", seed, id, got.Status, gone[id])
				}
			case initial[id] == StatusHanded && got.Status != StatusHanded:
				t.Fatalf("seed %d: 初めから handed のメモ %s が %s になった", seed, id, got.Status)
			}
		}
	}
}

// Prune が消すのは、経過が OpenRetention 以上のファイルと、ClosedRetention 以上で open でないメモ・読めないメモ・
// 一時ファイルだけ。ロックのファイルはどれだけ古くても消さない。返す数は消えたファイルの数。
func TestPrune_消えるのは保持期間を過ぎたファイルだけ(t *testing.T) {
	ages := []time.Duration{0, ClosedRetention - time.Second, ClosedRetention, ClosedRetention + time.Second, OpenRetention - time.Second, OpenRetention, OpenRetention + 24*time.Hour}
	statuses := []string{StatusOpen, StatusHanded, StatusDiscarded}
	type file struct {
		name, kind string
		age        time.Duration
	}
	for seed := range 60 {
		r := rand.New(rand.NewPCG(uint64(seed), 20)) // #nosec G115 -- seed は非負
		s := memStore()
		now := time.Now()
		var files []file
		for i := range 1 + r.IntN(5) {
			st := statuses[r.IntN(len(statuses))]
			id := mustAdd(t, s, testRepo, aside("メモ "+strconv.Itoa(i)), source("s1", "")).ID
			to := ""
			if st == StatusHanded {
				to = ToSession("S")
			}
			if _, _, err := s.Set(id, st, "", to); err != nil {
				t.Fatal(err)
			}
			files = append(files, file{id + ".json", st, ages[r.IntN(len(ages))]})
		}
		if r.IntN(2) == 0 {
			files = append(files, file{"broken.json", "broken", ages[r.IntN(len(ages))]})
			if err := afero.WriteFile(s.FS, filepath.Join(s.Dir, "broken.json"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if r.IntN(2) == 0 {
			files = append(files, file{".item.123", "temp", ages[r.IntN(len(ages))]})
			if err := afero.WriteFile(s.FS, filepath.Join(s.Dir, ".item.123"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		files = append(files, file{lockFile, "lock", ages[r.IntN(len(ages))]})
		for _, f := range files {
			setMtime(t, s, filepath.Join(s.Dir, f.name), now.Add(-f.age))
		}
		removed, err := s.Prune(now)
		if err != nil {
			t.Fatalf("seed %d: Prune() error = %v", seed, err)
		}
		gone := 0
		for _, f := range files {
			_, statErr := s.FS.Stat(filepath.Join(s.Dir, f.name))
			isGone := errors.Is(statErr, os.ErrNotExist)
			var want bool
			switch {
			case f.kind == "lock":
				want = false
			case f.age >= OpenRetention:
				want = true
			case f.age >= ClosedRetention:
				want = f.kind != StatusOpen
			}
			if isGone != want {
				t.Fatalf("seed %d: %s (%s、経過 %v) が消えたか %v (消えるべきか %v)\n  files: %+v", seed, f.name, f.kind, f.age, isGone, want, files)
			}
			if isGone {
				gone++
			}
		}
		if removed != gone {
			t.Fatalf("seed %d: Prune() が返した数 %d と消えたファイルの数 %d が違う", seed, removed, gone)
		}
	}
}

// checkHandoff は 1 つのメモについて、全 mod が止まった後の不変条件を見て、破れていればその説明を返す。
func checkHandoff(item Item, c *memoCounts, held bool) string {
	switch {
	case c.deliveries.Load() > 1:
		return "AtMostOneDelivery: 1 つのメモが 2 つ以上の宛先に渡った"
	case c.sessions.Load() > 1:
		return "AtMostOneSession: 1 つのメモから 2 つ以上のセッションが起きた"
	case c.deliveries.Load() > 0 && item.Status != StatusHanded:
		return "HandedWhenDelivered: 届いたメモが handed のままでない"
	case item.Status == StatusDiscarded && (c.deliveries.Load() > 0 || c.sessions.Load() > 0):
		return "捨てたメモが届いた、またはセッションを起こした"
	case item.Status == StatusOpen && held:
		return "open のメモを取ったままの mod がいる"
	case item.Status == StatusHanded && item.HandedTo == "":
		return "HandedHasDestination: handed のメモに宛先が無い"
	case item.Status != StatusHanded && item.HandedTo != "":
		return "OnlyHandedHasDestination: handed でないメモに宛先が残った"
	case c.delivered() != "" && item.HandedTo != c.delivered():
		return fmt.Sprintf("DeliveredWhereRecorded: 届いた先 %s とメモの宛先 %s が違う", c.delivered(), item.HandedTo)
	}
	return ""
}

// handoffMod は依存図を開いて取る・捨てるを押す 1 つの操作者 (アプリの park hand と park discard。parkhand が同じ公開 API で行う)。
type handoffMod struct {
	s       Store
	r       *rand.Rand
	mod     int
	memos   []string
	counts  map[string]*memoCounts
	holder  *claimHolder
	reached *handoffReached
}

// run は MaxAttempts 回まで、依存図を読んで open のメモを取りに行く。最初の読みの後は barrier で全 mod を揃える
// (Handoff.tla の Read → Claim)。破れを見つけたら failures に書く。
func (m *handoffMod) run(barrier func(), failures chan<- string) {
	for attempt := range handoffMaxAttempts {
		id := m.memos[m.r.IntN(len(m.memos))]
		view, err := m.s.Find("", StatusOpen)
		if err != nil {
			failures <- fmt.Sprintf("mod %d: Find() error = %v", m.mod, err)
			return
		}
		if attempt == 0 {
			barrier()
		}
		if !slices.ContainsFunc(view, func(it Item) bool { return it.ID == id }) {
			continue // 読んだ依存図で open でないメモには触らない
		}
		if m.r.IntN(5) == 0 {
			m.discard(id)
			continue
		}
		outcome := handoffOutcome(m.r.IntN(len(handoffOutcomeNames)))
		spawned := outcome == outcomeSpawnTimeout || (outcome == outcomeDelivered && m.r.IntN(2) == 0)
		to := m.destination(spawned)
		if _, _, err := m.s.Set(id, StatusHanded, StatusOpen, to); err != nil {
			m.reached.lost() // ほかの mod が先に取った、または捨てた
			continue
		}
		if other, ok := m.holder.acquire(id, m.mod); !ok {
			failures <- fmt.Sprintf("mod %d: mod %d が取っているメモ %s を取れた (Claim の排他が破れた)", m.mod, other, id)
			return
		}
		if msg := m.after(id, outcome, spawned, to); msg != "" {
			failures <- fmt.Sprintf("mod %d: %s", m.mod, msg)
			return
		}
	}
}

// discard は読んだ依存図で open だったメモを捨てる (Handoff.tla の Discard)。先に取られていれば失敗してよい。
func (m *handoffMod) discard(id string) {
	if _, _, err := m.s.Set(id, StatusDiscarded, StatusOpen, ""); err != nil {
		m.reached.lost()
		return
	}
	m.reached.discard()
}

// destination は取るときの宛先。spawn は起こす先の repo、それ以外は peer か self (どちらも session ID)。
func (m *handoffMod) destination(spawned bool) string {
	if spawned {
		return ToRepo(filepath.Join("/w", "repo"+strconv.Itoa(m.r.IntN(2))))
	}
	if m.r.IntN(2) == 0 {
		return ToSession("self" + strconv.Itoa(m.mod))
	}
	return ToSession("peer" + strconv.Itoa(m.r.IntN(3)))
}

// after は取ったメモに起きたこと (outcome) を写す。spawned は新しいセッションを起こして渡したか、to は取ったときの宛先。
// 戻したときだけ取っている印を外す (release)。
func (m *handoffMod) after(id string, outcome handoffOutcome, spawned bool, to string) string {
	m.reached.outcome(outcome)
	switch outcome {
	case outcomeDelivered:
		m.counts[id].deliver(to)
		if spawned {
			m.counts[id].sessions.Add(1)
		}
	case outcomeSpawnTimeout:
		m.counts[id].sessions.Add(1)
	case outcomeReverted:
		revert := func() error {
			_, _, err := m.s.Set(id, StatusOpen, StatusHanded, "")
			return err
		}
		if err := m.holder.release(id, revert); err != nil {
			return fmt.Sprintf("取ったメモ %s を戻せなかった: %v", id, err)
		}
	case outcomeRevertFailed:
	}
	return ""
}
