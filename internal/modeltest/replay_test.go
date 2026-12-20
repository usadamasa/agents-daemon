package modeltest

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// counter は数を 1 つ持つ置き場のモデル。inc は 1 増やし、clear は 2 以上なら 0 に戻す。
const counter = `TLC2 Version 2.19
"step;inc;[n |-> 0];[n |-> 1]"
"step;inc;[n |-> 1];[n |-> 2]"
"step;inc;[n |-> 2];[n |-> 3]"
"step;clear;[n |-> 0];[n |-> 0]"
"step;clear;[n |-> 1];[n |-> 1]"
"step;clear;[n |-> 2];[n |-> 0]"
"step;clear;[n |-> 3];[n |-> 0]"
"pair;inc;clear;[n |-> 2]"
"pair;clear;inc;[n |-> 2]"
"pair;inc;inc;[n |-> 0]"
`

const (
	path = "/state/n"
	lock = "/state/.lock"
)

func read(fsys statefs.FS) (int, error) {
	data, err := afero.ReadFile(fsys, path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(data))
}

// update は数を読んで next で書き換える。exclusive でなければ、読むのと書くのの間に相手が入れる。
func update(exclusive bool, next func(int) int) func(statefs.FS) error {
	return func(fsys statefs.FS) error {
		if exclusive {
			held, err := fsys.Lock(lock, statefs.Exclusive)
			if err != nil {
				return err
			}
			defer func() { _ = held.Unlock() }()
		}
		n, err := read(fsys)
		if err != nil {
			return err
		}
		return statefile.WriteFileAtomic(fsys, path, ".n.*", []byte(strconv.Itoa(next(n))))
	}
}

func subject(exclusive bool, inc func(int) int) Subject {
	return Subject{
		New: func() statefs.FS {
			fsys := statefsmem.New()
			if err := fsys.MkdirAll("/state", 0o750); err != nil {
				panic(err)
			}
			return fsys
		},
		Ops: map[string]func(statefs.FS) error{
			"inc": update(exclusive, inc),
			"clear": update(exclusive, func(n int) int {
				if n < 2 {
					return n
				}
				return 0
			}),
		},
		State: func(fsys statefs.FS) (State, error) {
			n, err := read(fsys)
			return State{"n": strconv.Itoa(n)}, err
		},
	}
}

func TestReplay(t *testing.T) {
	inc := func(n int) int { return n + 1 }
	tests := []struct {
		name    string
		subject Subject
		want    string // 空なら違いなし
	}{
		{"モデルどおりの実装", subject(true, inc), ""},
		{"操作の結果が違う", subject(true, func(n int) int { return n + 2 }), "n=0 で inc を行うと"},
		{"重なると更新を失う", subject(false, inc), "clear を動かすと"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := parse(counter)
			if err != nil {
				t.Fatal(err)
			}
			diffs, err := Replay(m, tt.subject)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(diffs, "\n")
			if tt.want == "" && got != "" {
				t.Errorf("違い = %s, want 無し", got)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("違い = %q, want %q を含む", got, tt.want)
			}
		})
	}
}

// 最後の状態だけを見ると、相手の書き込みを消した動きが、逆の順の結果と同じに見える。途中の状態で見分ける。
func TestExplains_途中の状態で順を見分ける(t *testing.T) {
	m, err := parse(counter)
	if err != nil {
		t.Fatal(err)
	}
	r := replayer{m: m}
	pair := Pair{A: "clear", B: "inc", Before: State{"n": "2"}}
	n := func(v string) State { return State{"n": v} }
	tests := []struct {
		name string
		seen observed
		want bool
	}{
		{"clearが先", observed{middle: n("1"), final: n("1")}, true},
		{"incが先", observed{middle: n("3"), final: n("0")}, true},
		{"待った後はどちらの順でもよい", observed{final: n("1")}, true},
		{"途中がclearの後で最後がincの後", observed{middle: n("1"), final: n("0")}, false},
		{"どの順でも出ない最後", observed{final: n("3")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.explains(pair, tt.seen); got != tt.want {
				t.Errorf("explains() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParse_読めない書き出しはerror(t *testing.T) {
	for name, out := range map[string]string{
		"書き出しが無い":    "TLC2 Version 2.19\n",
		"欄が足りない":     "\"step;inc;[n |-> 0]\"\n",
		"答えが割れる":     "\"step;inc;[n |-> 0];[n |-> 1]\"\n\"step;inc;[n |-> 0];[n |-> 2]\"\n",
		"pairが1つも無い": "\"step;inc;[n |-> 0];[n |-> 1]\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parse(out); err == nil {
				t.Error("error = nil, want error")
			}
		})
	}
}
