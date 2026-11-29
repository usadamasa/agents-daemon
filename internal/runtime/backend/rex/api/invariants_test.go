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

// runeCuts は s を文字の境目だけで n 個以下の断片に切る位置 (昇順、両端を含む) を返す。
func runeCuts(r *rand.Rand, s string) []int {
	var bounds []int
	for i := range s {
		if i > 0 {
			bounds = append(bounds, i)
		}
	}
	cuts := []int{0}
	for _, b := range bounds {
		if r.IntN(4) == 0 {
			cuts = append(cuts, b)
		}
	}
	return append(cuts, len(s))
}

// format が画面をどこで切って返しても (最初の応答と、続きの blob_read の各応答の長さが乱択)、Format は全部を読み、
// 連結した結果は元の画面と一致する。続きの途中で空の data が返ったら、途中までの画面を返さずに失敗する。
func TestClient_Formatはどこで分けて返された画面も欠けずに繋ぐ(t *testing.T) {
	const prefix = "com.superlogical.terminal."
	alphabet := []string{"a", "b", "\n", " ", "あ", "界", "\x1b[0m"}
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 92))
		var sb []byte
		for range r.IntN(200) {
			sb = append(sb, alphabet[r.IntN(len(alphabet))]...)
		}
		screen := string(sb)
		cuts := runeCuts(r, screen)
		// 続きの何番目かで空の data を返す (-1 なら返さない)。
		emptyAt := -1
		if len(cuts) > 2 && r.IntN(4) == 0 {
			emptyAt = r.IntN(len(cuts) - 2)
		}
		srv := controltest.New(t)
		srv.Handle(prefix+"format", func(json.RawMessage) (any, error) {
			if len(cuts) == 2 {
				return map[string]any{"content": screen, "total": len(screen), "eof": true}, nil
			}
			return map[string]any{"content": screen[:cuts[1]], "id": 7, "total": len(screen), "eof": false}, nil
		})
		var mu sync.Mutex
		blobCalls := 0
		srv.Handle(prefix+"blob_read", func(p json.RawMessage) (any, error) {
			var req struct {
				Args struct {
					Offset int `json:"offset"`
				} `json:"args"`
			}
			_ = json.Unmarshal(p, &req)
			mu.Lock()
			n := blobCalls
			blobCalls++
			mu.Unlock()
			if n == emptyAt {
				return map[string]any{"id": 7, "data": "", "total": len(screen), "eof": false}, nil
			}
			end := len(screen)
			for _, c := range cuts {
				if c > req.Args.Offset {
					end = c
					break
				}
			}
			if req.Args.Offset > len(screen) {
				return nil, &controltest.Error{Code: "invalid", Message: "offset", Status: 400}
			}
			return map[string]any{"id": 7, "data": screen[req.Args.Offset:end], "total": len(screen), "eof": end == len(screen)}, nil
		})
		c := api.New(func() (string, error) { return srv.Path, nil }, 5*time.Second)
		got, err := c.Format(context.Background(), "session:1", "block:1", api.FormatOptions{Trim: true})
		_ = c.Close()
		if emptyAt >= 0 {
			if err == nil {
				t.Fatalf("seed %d: %d 番目の blob_read が空を返したのに成功した (結果 %q、画面 %q)", seed, emptyAt, got, screen)
			}
			continue
		}
		if err != nil || got != screen {
			t.Fatalf("seed %d: 切り方 %v の Format = (%q, %v), want %q", seed, cuts, got, err, screen)
		}
	}
}
