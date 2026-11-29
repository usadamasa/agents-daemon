package daemonstate

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

const lockSeeds = 50

// 同じ lock file を並行に取りにいく任意の数の取得のうち、取れるのはちょうど 1 つで、残りはどれも ErrAlreadyRunning になる。
// 持ち主が離した後は、次の並行の取得でもちょうど 1 つが取れる (#227)。
// 同じ path を別々に open した fd は独立した open file description なので、同じ process の中でも flock は競合する。
func TestAcquireLock_並行の取得で持ち主は高々1つで離せば取り直せる(t *testing.T) {
	for seed := range lockSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		path := filepath.Join(t.TempDir(), "state", "daemon.lock")
		for round := range 1 + r.IntN(4) {
			n := 2 + r.IntN(15)
			files := make([]*os.File, n)
			errs := make([]error, n)
			start := make(chan struct{})
			var attempted, wg sync.WaitGroup
			attempted.Add(n)
			wg.Add(n)
			for i := range n {
				go func() {
					defer wg.Done()
					<-start
					files[i], errs[i] = AcquireLock(path)
					attempted.Done()
					// 取れた側は全員が試し終えるまで持ち続ける。
					attempted.Wait()
				}()
			}
			close(start)
			wg.Wait()

			var winners []int
			for i := range n {
				switch {
				case errs[i] == nil:
					winners = append(winners, i)
				case !errors.Is(errs[i], ErrAlreadyRunning):
					t.Fatalf("seed %d round %d: 取得 %d のエラーが ErrAlreadyRunning でない: %v", seed, round, i, errs[i])
				}
			}
			for _, i := range winners {
				if err := files[i].Close(); err != nil {
					t.Fatal(err)
				}
			}
			if len(winners) != 1 {
				t.Fatalf("seed %d round %d: %d 個の並行の取得のうち %d 個が lock を取った (want 1)", seed, round, n, len(winners))
			}
		}
	}
}
