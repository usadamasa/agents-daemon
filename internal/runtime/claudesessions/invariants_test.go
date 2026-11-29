package claudesessions

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
)

// claudeProc は pid の上で今動いている claude の process。written は自分の登録簿のファイルを書いたか。
type claudeProc struct {
	sid     string
	written bool
}

// Fill が pane に補う session ID は、その pane の前景の pid で今動いている claude が書いた登録簿のもの。
// まだ書いていなければ補わない (同じ pid で前に動いて落ちた process のファイルを使わない)。
func TestFill_補うのは今の前景のprocessのsession(t *testing.T) {
	t.Skip("runtime-75: pid 100 の claude A が登録簿を書いて落ち (ファイルが残る)、同じ pid 100 で新しい claude B が起きて" +
		"まだ登録簿を書いていない間、Fill は pane に A の session ID を補う。")
	pids := []int{100, 101, 102}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		dir := t.TempDir()
		s := Store{Dir: dir, Alive: func(int) bool { return true }}
		procs := map[int]*claudeProc{}
		gen := 0
		var ops []string
		script := []string{"start", "write", "crash", "start"}
		for step := range 30 {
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
				procs[pid] = &claudeProc{sid: fmt.Sprintf("sid-%d", gen)}
			case op == "write" && p != nil && !p.written:
				body := fmt.Sprintf(`{"pid":%d,"sessionId":%q}`, pid, p.sid)
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				p.written = true
			case op == "exit" && p != nil:
				// 正常に終わった claude は自分のファイルを消す。
				if p.written {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				delete(procs, pid)
			case op == "crash" && p != nil:
				delete(procs, pid)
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
			}
		}
	}
}
