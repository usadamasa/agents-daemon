package tell

// 送信の不変条件を、乱択の pane の変化と文面で確かめる。反例が出たら seed と入力を出すので、同じ seed で再現できる。

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
)

const invariantSeeds = 2000

// paneState は pane の前景と自己申告の 1 状態。safe は Enter を送っても prompt の承認にも shell のコマンドにもならないこと。
type paneState struct {
	name string
	pane multiplexer.Pane
	// gone なら PaneGet が失敗する。
	gone bool
	safe bool
}

func blockedPane(kind string) multiplexer.Pane {
	return multiplexer.Pane{PaneID: claudeID, Agent: "claude-code", AgentStatus: multiplexer.AgentStatusBlocked, AgentKind: kind, AgentMessage: "?", SessionID: sid}
}

var paneStates = []paneState{
	{name: "idle", pane: multiplexer.Pane{PaneID: claudeID, Agent: "claude-code", AgentStatus: multiplexer.AgentStatusIdle, SessionID: sid}, safe: true},
	{name: "working", pane: multiplexer.Pane{PaneID: claudeID, Agent: "claude-code", AgentStatus: multiplexer.AgentStatusWorking, SessionID: sid}, safe: true},
	{name: "permission", pane: blockedPane(multiplexer.AgentKindPermission)},
	{name: "question", pane: blockedPane(multiplexer.AgentKindQuestion)},
	{name: "auth", pane: blockedPane(multiplexer.AgentKindAuth)},
	{name: "shell", pane: multiplexer.Pane{PaneID: claudeID, SessionID: sid}},
	{name: "gone", gone: true},
}

// pane の前景と prompt は、Enter の前の読み直しより前のどの操作 (画面の読み、文面の送信、待ち、pane の読み) の間に
// 変わっても、Enter を送るのは pane が claude の前景で prompt を待っていない時点だけで、送るのは高々 1 回 (#372、#388)。
func TestRunner_Enterはpromptかshellが前景の時点では送らない(t *testing.T) {
	var sent, refusedAfterText int
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, seed))
		cur := paneStates[r.IntN(len(paneStates))]
		trace := []string{cur.name}
		// 操作の前に、確率 1/3 で pane の状態を変える。
		maybeChange := func(at string) {
			if r.IntN(3) == 0 {
				cur = paneStates[r.IntN(len(paneStates))]
				trace = append(trace, at+"→"+cur.name)
			}
		}
		var enters []string
		host := &multiplexerfake.Client{
			PaneGetFunc: func(_ context.Context, id string) (multiplexer.Pane, error) {
				maybeChange("PaneGet")
				if id != claudeID || cur.gone {
					return multiplexer.Pane{}, errors.New("block が無い")
				}
				return cur.pane, nil
			},
			PaneReadFunc: func(_ context.Context, _ string, opts multiplexer.PaneReadOptions) (string, error) {
				maybeChange("PaneRead")
				if opts.Styled {
					return emptyStyled, nil
				}
				return idleScreen, nil
			},
			SendTextFunc: func(context.Context, string, string) error {
				maybeChange("SendText")
				return nil
			},
			SendKeysFunc: func(context.Context, string, ...string) error {
				enters = append(enters, cur.name)
				if !cur.safe {
					trace = append(trace, "Enter@"+cur.name)
				}
				return nil
			},
		}
		runner := Runner{
			Host:   host,
			Blocks: func() (map[string]string, error) { return map[string]string{claudeID: sid}, nil },
			Sleep:  func(time.Duration) { maybeChange("Sleep") },
		}
		_, err := runner.Run(context.Background(), request("hello"))
		if len(enters) > 1 {
			t.Fatalf("seed %d: Enter を %d 回送った (trace %v)", seed, len(enters), trace)
		}
		for _, at := range enters {
			for _, s := range paneStates {
				if s.name == at && !s.safe {
					t.Fatalf("seed %d: pane が %s の時点で Enter を送った (trace %v)", seed, at, trace)
				}
			}
		}
		switch {
		case len(enters) == 1:
			sent++
		case len(host.SentTexts) == 1 && err != nil:
			refusedAfterText++
		}
	}
	// 性質が空振りしていないこと (Enter を送った場合と、文面を打った後に止めた場合の両方を踏む)。
	if sent == 0 || refusedAfterText == 0 {
		t.Fatalf("Enter を送った seed %d 件、文面を打った後に止めた seed %d 件。両方を踏んでいない", sent, refusedAfterText)
	}
}

// keptRunes は文面に残る文字。改行とタブ、空白、paste の印の文字、NBSP、全角、絵文字、結合文字を含む。
var keptRunes = []rune("ab Z09[~;\n\t あ漢字。🐦́ ")

// controlRunes は落とす制御文字。改行とタブ以外の C0、DEL、C1 の全部。
func controlRunes() []rune {
	var out []rune
	for c := rune(0); c < 0xa0; c++ {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			out = append(out, c)
		}
	}
	return out
}

// 任意の文面で、pane に打つ文面 (paste の囲みを除いた中身) は改行とタブ以外の制御文字を含まず、制御文字以外の文字は
// 1 つも欠けずに元の順で残る (#371)。
func TestRunner_打つ文面は制御文字を含まず残りの文字の順を保つ(t *testing.T) {
	controls := controlRunes()
	var wrapped int
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, seed))
		// 残る文字の列を先に決め、その間に制御文字と埋め込みの paste の終わりの印を差し込む。
		var input, kept strings.Builder
		kept.WriteString("x")
		input.WriteString("x")
		for range r.IntN(40) {
			switch r.IntN(5) {
			case 0:
				input.WriteRune(controls[r.IntN(len(controls))])
			case 1:
				// ESC が落ちて "[201~" だけが文字として残る。
				input.WriteString(pasteEnd)
				kept.WriteString(pasteEnd[1:])
			default:
				c := keptRunes[r.IntN(len(keptRunes))]
				input.WriteRune(c)
				kept.WriteRune(c)
			}
		}
		f := newFixture()
		if _, err := f.runner().Run(context.Background(), request(input.String())); err != nil {
			t.Fatalf("seed %d: Run(%q) error = %v", seed, input.String(), err)
		}
		if len(f.host.SentTexts) != 1 {
			t.Fatalf("seed %d: 打った文面 = %q", seed, f.host.SentTexts)
		}
		body := f.host.SentTexts[0]
		if inner, ok := strings.CutPrefix(body, pasteBegin); ok {
			if body, ok = strings.CutSuffix(inner, pasteEnd); !ok {
				t.Fatalf("seed %d: paste の囲みが閉じていない: %q", seed, f.host.SentTexts[0])
			}
			wrapped++
		}
		for _, c := range body {
			if unicode.IsControl(c) && c != '\n' && c != '\t' {
				t.Fatalf("seed %d: 打った文面 %q に制御文字 %U が残る (入力 %q)", seed, body, c, input.String())
			}
		}
		if body != kept.String() {
			t.Fatalf("seed %d: 打った文面 = %q, want %q (入力 %q)", seed, body, kept.String(), input.String())
		}
	}
	if wrapped == 0 {
		t.Fatalf("paste で囲む文面を %d seed で 1 度も踏んでいない", invariantSeeds)
	}
}
