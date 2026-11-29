package names

// 表示名の、どの入力でも破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を正当化する。
// 性質を弱めて通さない。

import (
	"math/rand/v2"
	"testing"
)

// 表示名は、セッションの名前と session ID がどう重なっても、2 つのセッションに同じ名前を付けない。
func TestAssign_2つのセッションに同じ表示名を付けない(t *testing.T) {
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
		names := Assign(ids, sessions)
		owner := map[string]string{}
		for id, name := range names {
			if other, ok := owner[name]; ok {
				t.Fatalf("seed %d: セッション %s と %s に同じ表示名 %q を付けた (名前 %v)", seed, other, id, name, sessions)
			}
			owner[name] = id
		}
	}
}
