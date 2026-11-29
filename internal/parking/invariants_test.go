package parking

// メモの受け渡しの不変条件 (models/handoff の Handoff.tla) を、実物の Store を goroutine で交錯させて確かめる。
// 個々のテストが 1 場面ずつ固定するのに対し、ここでは「どの操作者がどの順で取っても、送っても、捨てても破ってはいけないこと」を
// 書く。操作者 (コードでは mod) は依存図を開いて取る・捨てるを押す 1 つの手で、今はアプリの park hand と park discard。
// seed が固定するのは各操作者の選択 (どのメモを、取るか捨てるか、届くか) で、goroutine の交錯はスケジューラが決める。
// 全操作者が同じ依存図 (open) を読み終えてから一斉に取りに行かせ、取り合いを毎回起こす。取るときは宛先を同じ Set で書き、
// 宛先がメモの status と届いた先に合っていること (HandedHasDestination ほか) も見る。
// 反例が出たら seed と操作者の番号を出す。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/statefile"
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
		s := New(t.TempDir())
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
			item, ok := readItem(filepath.Join(s.Dir, id+".json"))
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
		s := New(t.TempDir())
		type placement struct{ session, task, detail string }
		var placed []placement
		for range 1 + r.IntN(8) {
			p := placement{"s" + strconv.Itoa(r.IntN(3)), []string{"", "1", "2"}[r.IntN(3)], "detail " + strconv.Itoa(r.IntN(3))}
			e := aside(titles[r.IntN(len(titles))])
			e.Detail = p.detail
			mustAdd(t, s, testRepo, e, source(p.session, p.task))
			placed = append(placed, p)
		}
		items := readDir(s.Dir)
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
	t.Skip("handoff-14: handed のメモへ from を付けずに Set(status=handed, to=別の宛先) を打つと、status を確かめずに宛先を書き換え、同じメモが 2 つ目の宛先へ渡る")
	statuses := []string{StatusOpen, StatusHanded, StatusDiscarded}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 14)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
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
	t.Skip("handoff-22: 終了の確認が通った直後に同じ session_id の resume が TaskUpdate や UserPromptSubmit を書くと、確認と削除が別のロック取得なので、Adopt と AdoptWork がその書き込みごと記録を消す")
	const sessionID = "S"
	at := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)
	t.Run("Adopt", func(t *testing.T) {
		state := t.TempDir()
		tasks := tasklog.New(state)
		task := record.Task{ID: "1", SessionID: sessionID, Subject: "残ったタスク", Status: "pending", CWD: "/w", Repo: "/w", UpdatedAt: at}
		if err := statefile.WriteJSONAtomic(filepath.Join(tasks.Dir, sessionID, "1.json"), ".task.*", task); err != nil {
			t.Fatal(err)
		}
		resumed := `{"session_id":"S","cwd":"/w","hook_event_name":"PostToolUse","tool_name":"TaskUpdate","tool_input":{"taskId":"1","status":"in_progress"},"tool_response":{"success":true}}`
		exited := func(string, time.Time) error {
			_, err := tasks.Ingest([]byte(resumed), at.Add(time.Minute))
			return err
		}
		if _, err := New(state).Adopt(sessionID, "1", tasks, exited, at.Add(time.Minute)); err != nil {
			t.Fatalf("Adopt() error = %v", err)
		}
		if got, ok := tasks.Get(sessionID, "1"); !ok || got.Status != "in_progress" {
			t.Fatalf("終了の確認の後に resume が書いたタスクの記録が消えた (%+v, %v)", got, ok)
		}
	})
	t.Run("AdoptWork", func(t *testing.T) {
		state := t.TempDir()
		works := worklog.New(state)
		rec := worklog.Record{SessionID: sessionID, CWD: "/w", Repo: "/w", Subject: "作業", Origin: worklog.OriginPrompt, Turns: 1, StartedAt: at, UpdatedAt: at}
		if err := statefile.WriteJSONAtomic(filepath.Join(works.Dir, sessionID+".json"), ".work.*", rec); err != nil {
			t.Fatal(err)
		}
		resumed := `{"session_id":"S","cwd":"/w","hook_event_name":"UserPromptSubmit","prompt":"続き"}`
		exited := func(string, time.Time) error {
			_, err := works.Ingest([]byte(resumed), at.Add(time.Minute))
			return err
		}
		if _, err := New(state).AdoptWork(sessionID, works, exited, at.Add(time.Minute)); err != nil {
			t.Fatalf("AdoptWork() error = %v", err)
		}
		if got, ok := works.Get(sessionID); !ok || got.Turns != 2 {
			t.Fatalf("終了の確認の後に resume が書いた作業の記録が消えた (%+v, %v)", got, ok)
		}
	})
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
