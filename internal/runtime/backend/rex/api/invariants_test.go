package api_test

// 呼び出しの不変条件を、乱択の切断の時機で確かめる。反例が出たら seed と呼び出しの番号を出すので、同じ seed で再現できる。

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/api"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/api/control/controltest"
)

// 切断の時機。0 は切らない。
const (
	_ = iota
	// cutBefore は呼ぶ前に server が接続を切る (client は切断をまだ検知していない)。
	cutBefore
	// cutAfterReceipt は server が request を受けて走らせた後、応答を返す前に接続を切る。
	cutAfterReceipt
)

// server が接続を切る時機がどこでも、server が request を受けるのは呼び出し 1 回につき高々 1 回 (重複しない)。
// 呼ぶ前に切れた接続への呼び出しは、張り直した接続で 1 回だけ受けて成功する (失われない)。受けた後に切れた
// request は打ち直さずに失敗を返す (#694)。
func TestClient_切断の時機によらずrequestは重複も消失もしない(t *testing.T) {
	var cutBeforeCalls, cutAfterCalls int
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, seed))
		srv := controltest.New(t)
		var mu sync.Mutex
		received := map[string]int{}
		cutOnReceipt := map[string]bool{}
		srv.Handle("test.op", func(p json.RawMessage) (any, error) {
			var req struct {
				Tag string `json:"tag"`
			}
			_ = json.Unmarshal(p, &req)
			mu.Lock()
			received[req.Tag]++
			cut := cutOnReceipt[req.Tag] && received[req.Tag] == 1
			mu.Unlock()
			if cut {
				srv.CloseConnections()
			}
			return map[string]any{}, nil
		})
		c := api.New(func() (string, error) { return srv.Path, nil }, 5*time.Second)
		type call struct {
			tag string
			cut int
			err error
		}
		var calls []call
		for i := range 1 + r.IntN(12) {
			cl := call{tag: fmt.Sprintf("%d-%d", seed, i), cut: r.IntN(3)}
			switch cl.cut {
			case cutBefore:
				srv.CloseConnections()
				cutBeforeCalls++
			case cutAfterReceipt:
				mu.Lock()
				cutOnReceipt[cl.tag] = true
				mu.Unlock()
				cutAfterCalls++
			}
			_, cl.err = c.Raw(context.Background(), "test.op", map[string]any{"tag": cl.tag})
			calls = append(calls, cl)
		}
		_ = c.Close()
		mu.Lock()
		for i, cl := range calls {
			n := received[cl.tag]
			switch {
			case n > 1:
				t.Fatalf("seed %d: %d 番目の呼び出し (切断 %d) を server が %d 回受けた (error %v)", seed, i, cl.cut, n, cl.err)
			case cl.cut != cutAfterReceipt && (cl.err != nil || n != 1):
				t.Fatalf("seed %d: %d 番目の呼び出し (切断 %d) の error = %v、server が受けた回数 = %d、1 回受けて成功するはず", seed, i, cl.cut, cl.err, n)
			case cl.cut == cutAfterReceipt && (cl.err == nil || n != 1):
				t.Fatalf("seed %d: %d 番目の呼び出しは受けた後に切れた。error = %v、server が受けた回数 = %d、1 回受けて失敗を返すはず", seed, i, cl.err, n)
			}
		}
		mu.Unlock()
	}
	if cutBeforeCalls == 0 || cutAfterCalls == 0 {
		t.Fatalf("呼ぶ前の切断 %d 回、受けた後の切断 %d 回。両方を踏んでいない", cutBeforeCalls, cutAfterCalls)
	}
}
