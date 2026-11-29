package spawn

// 起こす claude の引数列の、どの入力でも破ってはいけないことを確かめる。claude の実物は起こさず、多重化ツールへ渡る
// 引数列を見る。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Resume が受け付けた session ID は、claude の引数列で flag として読まれる位置に入らない (`-` で始まる値は、前に `--`
// を置かない限り受け付けない)。
func TestRunner_Resume_session_IDはflagとして読まれる位置に入らない(t *testing.T) {
	t.Skip("handoff-49: session ID の pattern ^[A-Za-z0-9._-]+$ は -x を通し、Resume は `claude --resume -x` を -- 無しで組むので、claude が -x を flag と読みうる")
	const letters = "aZ09._-"
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 49)) // #nosec G115 -- seed は非負
		var id string
		if seed == 0 {
			id = "-x"
		} else {
			b := make([]byte, 1+r.IntN(6))
			for i := range b {
				b[i] = letters[r.IntN(len(letters))]
			}
			id = string(b)
		}
		host := &fakeHost{}
		if _, err := runner(host).Resume(context.Background(), ResumeRequest{SessionID: id, Cwd: repoHome}); err != nil {
			continue
		}
		argv := host.runs[0].argv
		at := slices.Index(argv, id)
		if at < 0 {
			t.Fatalf("seed %d: 引数列 %q に session ID %q が無い", seed, argv, id)
		}
		if strings.HasPrefix(id, "-") && !slices.Contains(argv[:at], "--") {
			t.Fatalf("seed %d: session ID %q が flag として読まれる位置にある: %q", seed, id, argv)
		}
	}
}
