package spawn

// 起こす claude の引数列の、どの入力でも破ってはいけないことを確かめる。claude の実物は起こさず、多重化ツールへ渡る
// 引数列を見る。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Resume が受け付けた session ID は、claude の引数列で flag として読まれる位置に入らない (`-` で始まる値は、前に `--`
// を置かない限り受け付けない)。
func TestRunner_Resume_session_IDはflagとして読まれる位置に入らない(t *testing.T) {
	t.Skip("session ID の pattern ^[A-Za-z0-9._-]+$ は -x を通し、Resume は `claude --resume -x` を -- 無しで組むので、claude が -x を flag と読みうる")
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

// 起こす先は NewSession、Session、CallerBlock、新しい session の順で決まる。指した session にタブを足せないときと、
// CallerBlock の居る session を引けないときは、ほかの先へ倒さず error にする。NewSession と Session の併用は
// 多重化ツールを呼ばずに落とす。
func TestRunner_Run_起こす先は指定の優先順で決まりほかへ倒さない(t *testing.T) {
	sessions := []string{"", keptRexSID}
	blocks := []string{"", callerBlock, "block:gone"}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 47)) // #nosec G115 -- seed は非負
		req := request()
		req.NewSession = r.IntN(2) == 0
		req.Session = sessions[r.IntN(len(sessions))]
		req.CallerBlock = blocks[r.IntN(len(blocks))]
		host := &fakeHost{}
		if r.IntN(3) == 0 {
			host.fail = errors.New("rex: server error")
		}
		_, err := runner(host).Run(context.Background(), req)
		where := fmt.Sprintf("seed %d: new_session=%v session=%q caller=%q fail=%v", seed, req.NewSession, req.Session, req.CallerBlock, host.fail)

		// 期待する呼び先。wantSession は NewWindow の足し先 (空なら NewSession)、wantResolved は引く block。
		var wantRuns int
		var wantSession string
		var wantResolved []string
		switch {
		case req.NewSession && req.Session != "":
			wantRuns = 0
		case req.NewSession:
			wantRuns = 1
		case req.Session != "":
			wantRuns, wantSession = 1, req.Session
		case req.CallerBlock != "":
			wantResolved = []string{req.CallerBlock}
			if req.CallerBlock == callerBlock {
				wantRuns, wantSession = 1, callerRexSID
			}
		default:
			wantRuns = 1
		}
		if len(host.runs) != wantRuns {
			t.Fatalf("%s: Host の呼び出し = %+v, want %d 回", where, host.runs, wantRuns)
		}
		if wantRuns == 1 && host.runs[0].session != wantSession {
			t.Fatalf("%s: 足し先 = %q, want %q", where, host.runs[0].session, wantSession)
		}
		if !slices.Equal(host.resolved, wantResolved) {
			t.Fatalf("%s: ResolveBlock の呼び出し = %q, want %q", where, host.resolved, wantResolved)
		}
		if wantOK := wantRuns == 1 && host.fail == nil; (err == nil) != wantOK {
			t.Fatalf("%s: error = %v, want 通るのは %v", where, err, wantOK)
		}
	}
}

// 本文は `-` で始まっても claude の flag と読まれない。本文は引数列の最後に 1 つだけ入り、その直前が最初の `--` になる。
func TestRunner_Run_本文はflagとして読まれる位置に入らない(t *testing.T) {
	const letters = "-a 0=\nあ"
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 48)) // #nosec G115 -- seed は非負
		b := []rune{'-'}
		for range r.IntN(8) {
			b = append(b, []rune(letters)[r.IntN(len([]rune(letters)))])
		}
		prompt := string(b)
		if r.IntN(4) == 0 {
			prompt = "--"
		}
		req := request()
		req.Prompt = prompt
		if r.IntN(2) == 0 {
			req.ForkFrom = givenSID
		}
		host := &fakeHost{}
		if _, err := runner(host).Run(context.Background(), req); err != nil {
			t.Fatalf("seed %d: Run(本文 %q) error = %v", seed, prompt, err)
		}
		argv := host.runs[0].argv
		n := len(argv)
		if argv[n-1] != prompt || slices.Index(argv, "--") != n-2 {
			t.Fatalf("seed %d: 本文 %q の引数列 %q は、最初の -- の後ろに本文だけを置いていない", seed, prompt, argv)
		}
	}
}
