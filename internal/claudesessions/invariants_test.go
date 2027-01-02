package claudesessions

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
)

// claudeProc は pid の上で今動いている claude の process。written は自分の登録簿のファイルを書いたか、started は起動した時刻。
type claudeProc struct {
	sid     string
	written bool
	started time.Time
}

// Fill が pane に補う session ID は、その pane の前景の pid で今動いている claude が書いた登録簿のもの。
// まだ書いていなければ補わない (同じ pid で前に動いて落ちた process のファイルを使わない)。
// 時計は操作ごとに 1 秒進め、process の起動時刻と登録簿のファイルの mtime をその時計で置く。
func TestFill_補うのは今の前景のprocessのsession(t *testing.T) {
	pids := []int{100, 101, 102}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		procs := map[int]*claudeProc{}
		s := memStore(t)
		s.Alive = func(int) bool { return true }
		s.StartedAt = func(pid int) (time.Time, bool) {
			if p := procs[pid]; p != nil {
				return p.started, true
			}
			return time.Time{}, false
		}
		dir := s.Dir
		clock := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		gen := 0
		var ops []string
		script := []string{"start", "write", "crash", "start"}
		for step := range 30 {
			clock = clock.Add(time.Second)
			op := []string{"start", "write", "exit", "crash"}[r.IntN(4)]
			pid := pids[r.IntN(len(pids))]
			if seed == 0 && step < len(script) {
				op, pid = script[step], 100
			}
			ops = append(ops, fmt.Sprintf("%s(%d)", op, pid))
			path := filepath.Join(dir, fmt.Sprintf("%d.json", pid))
			p := procs[pid]
			switch {
			case op == "start" && p == nil:
				gen++
				procs[pid] = &claudeProc{sid: fmt.Sprintf("sid-%d", gen), started: clock}
			case op == "write" && p != nil && !p.written:
				body := fmt.Sprintf(`{"pid":%d,"sessionId":%q}`, pid, p.sid)
				if err := afero.WriteFile(s.FS, path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := s.FS.Chtimes(path, clock, clock); err != nil {
					t.Fatal(err)
				}
				p.written = true
			case op == "exit" && p != nil:
				// 正常に終わった claude は自分のファイルを消す。
				if p.written {
					if err := s.FS.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				delete(procs, pid)
			case op == "crash" && p != nil:
				delete(procs, pid)
			}
			ids, err := s.SessionIDs()
			if err != nil {
				t.Fatal(err)
			}
			for pid, p := range procs {
				panes := []multiplexer.Pane{{PaneID: "p", Agent: "claude", PID: pid}}
				if err := s.Fill(panes); err != nil {
					t.Fatal(err)
				}
				want := ""
				if p.written {
					want = p.sid
				}
				if panes[0].SessionID != want {
					t.Fatalf("seed %d: pid %d の pane に %q を補った, want %q (操作 %v)", seed, pid, panes[0].SessionID, want, ops)
				}
				// doctor が pid から引く session も、同じ pid で前に落ちた process のものにならない (#791)。
				if ids[pid] != want {
					t.Fatalf("seed %d: SessionIDs() が pid %d に %q を返した, want %q (操作 %v)", seed, pid, ids[pid], want, ops)
				}
			}
		}
	}
}

// Fill は、既に SessionID のある pane、前景の pid が 0 の pane、Claude でない pane をどの欄も変えない。
// 残りの pane は SessionID だけが変わり、登録簿にその pid があればその session ID、無ければ空のまま。pane の数と順は変えない。
func TestFill_補う対象でないpaneは変えない(t *testing.T) {
	pids := []int{0, 100, 101, 102, 103}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 76)) // #nosec G115 -- seed は非負
		s := memStore(t)
		registered := map[int]string{}
		for _, pid := range pids[1:] {
			if r.IntN(2) == 0 {
				registered[pid] = fmt.Sprintf("reg-%d", pid)
				write(t, s, fmt.Sprintf("%d.json", pid), fmt.Sprintf(`{"pid":%d,"sessionId":%q}`, pid, registered[pid]))
			}
		}
		var panes []multiplexer.Pane
		for i := range r.IntN(8) {
			panes = append(panes, multiplexer.Pane{
				PaneID:      fmt.Sprint("b", i),
				CWD:         fmt.Sprint("/w/", i),
				Agent:       []string{"claude", "Claude", "", "zsh"}[r.IntN(4)],
				AgentStatus: multiplexer.AgentStatusIdle,
				SessionID:   []string{"", "", "from-statusline"}[r.IntN(3)],
				PID:         pids[r.IntN(len(pids))],
				Location:    multiplexer.Location{SessionID: "rs", WindowID: "w"},
			})
		}
		before := append([]multiplexer.Pane(nil), panes...)

		if err := s.Fill(panes); err != nil {
			t.Fatalf("seed %d: Fill error = %v", seed, err)
		}
		if len(panes) != len(before) {
			t.Fatalf("seed %d: pane の数が %d から %d に変わった", seed, len(before), len(panes))
		}
		for i, b := range before {
			want := b
			claude := b.Agent == "claude" || b.Agent == "Claude"
			if b.SessionID == "" && b.PID != 0 && claude {
				want.SessionID = registered[b.PID]
			}
			if !reflect.DeepEqual(panes[i], want) {
				t.Fatalf("seed %d: pane %d が %+v から %+v になった, want %+v", seed, i, b, panes[i], want)
			}
		}
	}
}
