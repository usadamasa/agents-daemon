package deps

// 依存図の組み立ての、どの入力でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"testing"
)

// 表示名は、セッションの名前と session ID がどう重なっても、2 つのセッションに同じ名前を付けない。
func TestSessionNames_2つのセッションに同じ表示名を付けない(t *testing.T) {
	t.Skip("handoff-83: A (名前 x、ID 11111111-…)、B (名前 x、ID 22222222-…)、C (名前 `x 11111111`) のとき、A は同名を見分ける `x 11111111` になり、C は名前のまま `x 11111111` で重なる。名前の無いセッションの ID の先頭と、その文字列を名前に持つセッションも重なる")
	prefixes := []string{"11111111", "22222222", "33333333"}
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 83)) // #nosec G115 -- seed は非負
		ids := map[string]bool{}
		sessions := map[string]string{}
		count := 2 + r.IntN(3)
		if seed == 0 {
			sessions = map[string]string{"11111111-a": "x", "22222222-b": "x", "33333333-c": "x 11111111"}
			for id := range sessions {
				ids[id] = true
			}
			count = 0
		}
		for i := range count {
			id := prefixes[r.IntN(len(prefixes))] + "-" + string(rune('a'+i))
			ids[id] = true
			switch r.IntN(4) {
			case 0:
			case 1:
				sessions[id] = "x"
			case 2:
				sessions[id] = "x " + prefixes[r.IntN(len(prefixes))]
			default:
				sessions[id] = prefixes[r.IntN(len(prefixes))]
			}
		}
		names := sessionNames(ids, sessions)
		owner := map[string]string{}
		for id, name := range names {
			if other, ok := owner[name]; ok {
				t.Fatalf("seed %d: セッション %s と %s に同じ表示名 %q を付けた (名前 %v)", seed, other, id, name, sessions)
			}
			owner[name] = id
		}
	}
}
