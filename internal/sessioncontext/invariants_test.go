package sessioncontext

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// ListMultiplexerBlocks は各 block に、その block の記録のうち observed_at が最新のもの (同値なら session ID の名前順で先)
// の session を返す。記録を書いた順には依らない。
func TestListMultiplexerBlocks_最新の記録を書いた順に依らず選ぶ(t *testing.T) {
	base := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	blocks := []string{"block:1", "block:2", "block:3"}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		type rec struct {
			sid   string
			block string
			at    int64
		}
		var recs []rec
		for i := range 1 + r.IntN(8) {
			recs = append(recs, rec{
				sid:   fmt.Sprintf("s%02d", r.IntN(50)*100+i),
				block: blocks[r.IntN(len(blocks))],
				// 秒の幅を狭くして observed_at の同値を作る。
				at: base.Unix() + int64(r.IntN(3)),
			})
		}
		for _, i := range r.Perm(len(recs)) {
			x := recs[i]
			err := s.Write(Record{SessionID: x.sid, ObservedAt: time.Unix(x.at, 0), Multiplexer: &MultiplexerRef{Kind: MultiplexerKindRex, Block: x.block}})
			if err != nil {
				t.Fatal(err)
			}
		}
		want := map[string]rec{}
		for _, x := range recs {
			w, ok := want[x.block]
			if !ok || x.at > w.at || (x.at == w.at && x.sid < w.sid) {
				want[x.block] = x
			}
		}
		got, err := s.ListMultiplexerBlocks(MultiplexerKindRex)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("seed %d: block の数 %d, want %d (記録 %+v、結果 %v)", seed, len(got), len(want), recs, got)
		}
		for block, w := range want {
			if got[block] != w.sid {
				t.Fatalf("seed %d: block %s の session = %v, want %s (記録 %+v)", seed, block, got, w.sid, recs)
			}
		}
	}
}
