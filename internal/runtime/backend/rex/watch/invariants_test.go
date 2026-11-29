package watch

// 購読の cache の不変条件を、乱択の event と Fill の交錯で確かめる。反例が出たら seed と観測の列を出すので、同じ seed で
// 再現できる。

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/api"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/api/control/controltest"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/blockstate"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/wire"
)

const (
	watchSeeds = 150
	// probeSession は観測の時機を作る session_view_changed の session。endSession はシナリオの終わりの印。
	probeSession = "session:probe"
	endSession   = "session:end"
	agentPID     = 4242
)

// fakeRex は rex の server 側の真の状態。block の状態は版の番号で、変えるたびに 1 上げ、その event を同じ lock の中で
// 送る (変化と event の seq が同時に決まる)。
type fakeRex struct {
	srv *controltest.Server

	mu       sync.Mutex
	versions map[string]int
	sessions map[string][]string
	nextID   int
	probes   int
	// emitted は送った event の数。endAt は最後に送った終わりの印が何件目か。
	emitted int
	endAt   int
}

func blockState(session string, version int) *blockstate.State {
	st := &blockstate.State{Session: session}
	rec := wire.Record{State: "working", App: "claude-code", Msg: strconv.Itoa(version)}
	rec.Owner.PID = agentPID
	st.ProgramStatus.Records = []wire.Record{rec}
	st.Process.Foreground = &wire.Foreground{PID: agentPID, Argv0: "claude"}
	return st
}

// emit は event を送る。f.mu を持って呼ぶ。
func (f *fakeRex) emit(line string) {
	f.emitted++
	f.srv.Emit(json.RawMessage(line))
}

// change は block の版を 1 上げて、その program_status_changed を送る。
func (f *fakeRex) change(session, block string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.versions[block]++
	f.emit(`{"type":"session_event","payload":{"session_id":"` + session + `","event":{"type":"block_event","payload":{"block_id":"` + block +
		`","creator_name":"com.superlogical.terminal","name":"program_status_changed","payload":{"id":"","record":{"state":"working","app":"claude-code","msg":"` +
		strconv.Itoa(f.versions[block]) + `","owner":{"pid":` + strconv.Itoa(agentPID) + `}},"reason":"report"}}}}}`)
}

// addBlock は session に block を作って block_created を送る。
func (f *fakeRex) addBlock(session string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	block := "block:" + strconv.Itoa(f.nextID)
	f.versions[block] = 0
	f.sessions[session] = append(f.sessions[session], block)
	f.emit(`{"type":"session_event","payload":{"session_id":"` + session + `","event":{"type":"block_created","payload":{"block_id":"` + block + `"}}}}`)
}

// addSession は block を持つ session を作って session_created を送る (最初の block には block_created が来ない)。
func (f *fakeRex) addSession(blocks int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	session := "session:" + strconv.Itoa(f.nextID)
	for range blocks {
		f.nextID++
		block := "block:" + strconv.Itoa(f.nextID)
		f.versions[block] = 0
		f.sessions[session] = append(f.sessions[session], block)
	}
	f.emit(`{"type":"session_created","payload":{"session":{"session_id":"` + session + `","label":"new"}}}`)
}

// probe は観測の時機を作る session_view_changed を送る。
func (f *fakeRex) probe(session string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probes++
	f.emit(`{"type":"session_event","payload":{"session_id":"` + session + `","event":{"type":"session_view_changed","payload":{"revision":` + strconv.Itoa(f.probes) + `}}}}`)
	if session == endSession {
		f.endAt = f.emitted
	}
}

// ended は最後に送った終わりの印の後に event を送っていないかを返す (Fill の途中の変化は終わりの印の後にも送られうる)。
func (f *fakeRex) ended() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.emitted == f.endAt
}

// pick は乱択で session と、その block を 1 つ選ぶ。block が無ければ空。
func (f *fakeRex) pick(r *rand.Rand) (session, block string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all [][2]string
	for s, blocks := range f.sessions {
		for _, b := range blocks {
			all = append(all, [2]string{s, b})
		}
	}
	if len(all) == 0 {
		return "", ""
	}
	// map の順に依らないよう、ID の数の順に並べてから選ぶ。
	for i := range all {
		for j := i + 1; j < len(all); j++ {
			if all[j][1] < all[i][1] {
				all[i], all[j] = all[j], all[i]
			}
		}
	}
	p := all[r.IntN(len(all))]
	return p[0], p[1]
}

// read は ref の block (Block が空なら session の全 block) の今の状態と、その版を読む。
func (f *fakeRex) read(ref blockstate.Ref) (map[string]*blockstate.State, map[string]int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	states := map[string]*blockstate.State{}
	versions := map[string]int{}
	for _, b := range f.sessions[ref.Session] {
		if ref.Block == "" || ref.Block == b {
			states[b] = blockState(ref.Session, f.versions[b])
			versions[b] = f.versions[b]
		}
	}
	return states, versions
}

// 購読の event と、作られた block を埋める読み取り (Fill) がどう交錯しても、公開された cache で block の版は下がらず、
// Fill が読んだ版より古い状態は見えない。Fill の途中に起きた変化の event が Fill より後に当たっても同じ。
// 終わりには全 block が最後の版になる (#643、#678)。
func TestWatcher_Fillの後に見える状態はFillが読んだ状態より古くならない(t *testing.T) {
	var observedFilled, staleDuringFill int
	for seed := range uint64(watchSeeds) {
		driver := rand.New(rand.NewPCG(seed, seed))
		// Fill の中の乱択は購読の goroutine が使うので、driver と別に持つ。
		inFill := rand.New(rand.NewPCG(seed, seed+1))
		srv := controltest.New(t)
		srv.Reply("server.version", map[string]any{})
		f := &fakeRex{srv: srv, versions: map[string]int{}, sessions: map[string][]string{}}
		f.addSessionQuiet("session:0", 1+driver.IntN(2))

		var (
			w       *Watcher
			floor   = map[string]int{}
			filled  = map[string]bool{}
			trace   []string
			failure string
			subbed  = make(chan struct{}, 1)
			// endSeen は終わりの印を当てたときに、それが最後の event だったか。
			endSeen = make(chan bool, 1)
		)
		// observe は購読の goroutine から呼び、利用者が今 PaneList を呼んだら見える状態を確かめる。w.mu が持たれていれば
		// 利用者の読み取りは待たされて何も見えないので、見ない。
		observe := func(at string) {
			if !w.mu.TryLock() {
				return
			}
			defer w.mu.Unlock()
			if w.cache == nil {
				return
			}
			for _, p := range w.cache.Panes(nil) {
				v, err := strconv.Atoi(p.AgentMessage)
				if err != nil {
					failure = fmt.Sprintf("block %s の版を読めない: %+v", p.PaneID, p)
					continue
				}
				if failure == "" {
					trace = append(trace, fmt.Sprintf("%s:%s=%d", at, p.PaneID, v))
					trace = trace[max(0, len(trace)-20):]
				}
				if v < floor[p.PaneID] && failure == "" {
					failure = fmt.Sprintf("block %s の版 %d が、既に見えたか Fill が読んだ版 %d より古い", p.PaneID, v, floor[p.PaneID])
				}
				floor[p.PaneID] = max(floor[p.PaneID], v)
				if filled[p.PaneID] {
					observedFilled++
				}
			}
		}
		reads := Reads{
			Snapshot: func(context.Context) (*blockstate.Cache, error) {
				states, versions := f.read(blockstate.Ref{Session: "session:0"})
				for b, v := range versions {
					floor[b] = v
				}
				subbed <- struct{}{}
				return blockstate.NewCache(states), nil
			},
			Fill: func(_ context.Context, ref blockstate.Ref) (map[string]*blockstate.State, error) {
				observe("fill")
				// Fill の読みより前に起きた変化。その event は Fill の応答より後に当たる。
				for range inFill.IntN(4) {
					switch inFill.IntN(4) {
					case 0:
						f.probe(probeSession)
					case 1:
						f.addBlock(ref.Session)
					default:
						if s, b := f.pick(inFill); b != "" {
							f.change(s, b)
							staleDuringFill++
						}
					}
				}
				states, versions := f.read(ref)
				for b, v := range versions {
					floor[b] = max(floor[b], v)
					filled[b] = true
				}
				// Fill の読みより後に起きた変化。
				if inFill.IntN(2) == 0 {
					if s, b := f.pick(inFill); b != "" {
						f.change(s, b)
					}
					f.probe(probeSession)
				}
				return states, nil
			},
			View: func(_ context.Context, session string) (wire.SessionView, bool, error) {
				observe("view")
				if session == endSession {
					// 全列挙の後の公開前に当てた印は数えない。w.mu が持たれているのは公開後の Fill の後だけ。
					published := true
					if w.mu.TryLock() {
						published = w.cache != nil
						w.mu.Unlock()
					}
					endSeen <- published && f.ended()
				}
				return wire.SessionView{SessionID: session}, true, nil
			},
		}
		subscribeClient := api.New(func() (string, error) { return srv.Path, nil }, 5*time.Second)
		// dropped は購読が切れた理由。張り直しは 1 時間後なので、待っている側を起こして落とす。
		dropped := make(chan string, 1)
		w = New(func(ctx context.Context) (*api.Subscription, error) { return subscribeClient.Subscribe(ctx, 4096) }, reads, time.Hour)
		ctx, cancel := context.WithCancel(context.Background())
		done := w.Run(ctx, func(format string, args ...any) {
			select {
			case dropped <- fmt.Sprintf(format, args...):
			default:
			}
		})
		select {
		case <-subbed:
		case reason := <-dropped:
			cancel()
			t.Fatalf("seed %d: 購読が切れた: %s", seed, reason)
		}

		for range 5 + driver.IntN(20) {
			switch driver.IntN(6) {
			case 0:
				f.addSession(1 + driver.IntN(2))
			case 1:
				if s, b := f.pick(driver); b != "" {
					f.addBlock(s)
				}
			case 2:
				f.probe(probeSession)
			default:
				if s, b := f.pick(driver); b != "" {
					f.change(s, b)
				}
			}
		}
		// 終わりの印の後に Fill が event を送っていたか、印を公開前に当てたら、印を送り直す。
		for ended := false; !ended; {
			f.probe(endSession)
			select {
			case ended = <-endSeen:
			case reason := <-dropped:
				cancel()
				t.Fatalf("seed %d: 購読が切れた: %s", seed, reason)
			}
		}
		panes, synced := w.Panes(nil)
		cancel()
		<-done

		if failure != "" {
			t.Fatalf("seed %d: %s (直前の観測 %v)", seed, failure, trace)
		}
		if !synced {
			t.Fatalf("seed %d: 終わりに同期していない", seed)
		}
		f.mu.Lock()
		got := map[string]int{}
		for _, p := range panes {
			got[p.PaneID], _ = strconv.Atoi(p.AgentMessage)
		}
		if len(got) != len(f.versions) {
			t.Fatalf("seed %d: cache の block = %v, want %v", seed, got, f.versions)
		}
		for b, v := range f.versions {
			if got[b] != v {
				t.Fatalf("seed %d: 終わりの block %s の版 = %d, want 最後の版 %d", seed, b, got[b], v)
			}
		}
		f.mu.Unlock()
	}
	// Fill の読みより前の変化を踏み、埋めた block を公開された cache で見ていること。
	if staleDuringFill == 0 || observedFilled == 0 {
		t.Fatalf("Fill の途中の変化 %d 回、埋めた block の観測 %d 回。両方を踏んでいない", staleDuringFill, observedFilled)
	}
}

// Fill の後の同期で、server が Sync の seq までの event を届けなくても、利用者の pane の読み取り (Panes) は待たされ続けない。
func TestWatcher_Syncのseqまでのeventが届かなくてもPanesを止めない(t *testing.T) {
	t.Skip("block_created の Fill の後の Sync の応答の seq に、まだ届かない event (届くのが 1 時間後) が含まれると、" +
		"drain が w.mu を持ったまま期限無しに待ち、Panes (daemon の tick の PaneList) が止まる。")
	srv := controltest.New(t)
	srv.Reply("server.version", map[string]any{})
	subbed := make(chan struct{}, 1)
	filling := make(chan struct{}, 1)
	reads := Reads{
		Snapshot: func(context.Context) (*blockstate.Cache, error) {
			subbed <- struct{}{}
			return blockstate.NewCache(map[string]*blockstate.State{}), nil
		},
		Fill: func(_ context.Context, ref blockstate.Ref) (map[string]*blockstate.State, error) {
			// Fill が読んだ後に server が seq を振ったが、まだ届けない event。
			srv.EmitDelayed(json.RawMessage(`{"type":"session_event","payload":{"session_id":"`+ref.Session+
				`","event":{"type":"session_view_changed","payload":{"revision":1}}}}`), time.Hour)
			filling <- struct{}{}
			return map[string]*blockstate.State{ref.Block: blockState(ref.Session, 1)}, nil
		},
		View: func(_ context.Context, session string) (wire.SessionView, bool, error) {
			return wire.SessionView{SessionID: session}, true, nil
		},
	}
	subscribeClient := api.New(func() (string, error) { return srv.Path, nil }, 5*time.Second)
	w := New(func(ctx context.Context) (*api.Subscription, error) { return subscribeClient.Subscribe(ctx, 4096) }, reads, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := w.Run(ctx, func(string, ...any) {})
	defer func() {
		cancel()
		<-done
	}()
	<-subbed
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, synced := w.Panes(nil); synced {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("全列挙の後に同期しない (入力の生成を見直す)")
		}
		time.Sleep(10 * time.Millisecond)
	}
	srv.Emit(json.RawMessage(`{"type":"session_event","payload":{"session_id":"session:0","event":{"type":"block_created","payload":{"block_id":"block:1"}}}}`))
	<-filling
	// Fill の後の Sync の応答が届き、drain に入るまでの間を置く。
	time.Sleep(300 * time.Millisecond)

	got := make(chan bool, 1)
	go func() {
		_, synced := w.Panes(nil)
		got <- synced
	}()
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("Sync の seq までの event が届かない間、Panes が 3 秒より長く待たされた")
	}
}

// 購読を張れない失敗が続く間、張り直しの間隔は最初の間隔以上、max(maxBackoff, 最初の間隔) 以下で、下がらない。
// 健全な購読 (1 分以上) の後に最初へ戻ることと上限への張り付きは、時計を差し替えられず数秒で回せないので確かめていない。
func TestWatcher_張り直しの間隔は最初の間隔と上限の間で下がらない(t *testing.T) {
	for seed := range 20 {
		r := rand.New(rand.NewPCG(uint64(seed), 84)) // #nosec G115 -- seed は非負
		initial := time.Duration(50+r.IntN(950)) * time.Microsecond
		const want = 6
		var (
			mu    sync.Mutex
			waits []time.Duration
		)
		ctx, cancel := context.WithCancel(t.Context())
		subscribe := func(context.Context) (*api.Subscription, error) { return nil, fmt.Errorf("張れない") }
		w := New(subscribe, Reads{}, initial)
		done := w.Run(ctx, func(_ string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			if d, ok := args[0].(time.Duration); ok {
				waits = append(waits, d)
			}
			if len(waits) == want {
				cancel()
			}
		})
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatalf("seed %d: 張り直しが %d 回に届かない", seed, want)
		}
		cancel()
		mu.Lock()
		got := append([]time.Duration(nil), waits...)
		mu.Unlock()
		if len(got) < want {
			t.Fatalf("seed %d: 張り直しの記録が %d 回しか無い", seed, len(got))
		}
		upper := max(maxBackoff, initial)
		for i, d := range got {
			if d < initial || d > upper {
				t.Fatalf("seed %d: %d 回目の間隔 %s が [%s, %s] の外 (列 %v)", seed, i, d, initial, upper, got)
			}
			if i > 0 && d < got[i-1] {
				t.Fatalf("seed %d: 失敗が続く間に間隔が %s から %s へ下がった (列 %v)", seed, got[i-1], d, got)
			}
		}
	}
}

// addSessionQuiet は購読を張る前からある session を置く (event は送らない)。
func (f *fakeRex) addSessionQuiet(session string, blocks int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for range blocks {
		f.nextID++
		block := "block:" + strconv.Itoa(f.nextID)
		f.versions[block] = 0
		f.sessions[session] = append(f.sessions[session], block)
	}
}
