package focus

// 表示させる window の選び方の、どの block の並びでも破ってはいけないことを確かめる。Rex.app の実物は叩かず、fakeHost
// に頼まれた表示を見る。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
)

// 閉じた block と window に置かれていない block には表示を頼まず、表示を頼むのは window のある block のうち ID の
// 最も大きい 1 つの window に 1 回だけ。表示を断られたら、ほかの block では頼み直さずに error を返す。
func TestRun_表示は使えるblockのうち最も新しい1つに1回だけ頼む(t *testing.T) {
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 59)) // #nosec G115 -- seed は非負
		h := &fakeHost{windows: map[string]string{}, closed: map[string]bool{}}
		blocks := map[string]string{}
		newest := "" // 使える block のうち ID の最も大きいもの
		for i := range r.IntN(6) {
			id := fmt.Sprintf("block:%02d", r.IntN(20))
			if r.IntN(4) == 0 {
				blocks[id] = "another-session"
				h.windows[id] = "window:other"
				continue
			}
			blocks[id] = sessionID
			switch r.IntN(3) {
			case 0:
				h.closed[id] = true
				h.windows[id] = "window:closed"
			case 1:
				// window に置かれていない
			default:
				h.windows[id] = fmt.Sprintf("window:%d", i)
			}
		}
		for id, sid := range blocks {
			if sid == sessionID && !h.closed[id] && h.windows[id] != "" && id > newest {
				newest = id
			}
		}
		refused := errors.New("Rex.app が断った")
		if r.IntN(3) == 0 {
			h.showErr = refused
		}
		got, err := run(h, blocks)
		where := fmt.Sprintf("seed %d: blocks=%v closed=%v windows=%v showErr=%v", seed, blocks, h.closed, h.windows, h.showErr)

		if newest == "" {
			if err == nil || len(h.shown) != 0 {
				t.Fatalf("%s: 使える block が無いのに Run() = (%+v, %v)、表示を頼んだ先 = %v", where, got, err, h.shown)
			}
			continue
		}
		if len(h.shown) != 1 || h.shown[0] != [2]string{rexSession, h.windows[newest]} {
			t.Fatalf("%s: 表示を頼んだ先 = %v, want %s の %s へ 1 回だけ", where, h.shown, newest, h.windows[newest])
		}
		if h.showErr != nil {
			if !errors.Is(err, refused) {
				t.Fatalf("%s: error = %v, want 断られた理由", where, err)
			}
			continue
		}
		if err != nil || got != (Result{PaneID: newest, RexSessionID: rexSession, WindowID: h.windows[newest]}) {
			t.Fatalf("%s: Run() = (%+v, %v), want %s の window", where, got, err, newest)
		}
	}
}
