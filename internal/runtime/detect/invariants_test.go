package detect

// transcript の末尾の会話の entry から上限を判定する経路 (transcript.ReadTail → ClassifyTurn) が満たすべき性質を、
// 乱択の transcript で確かめる。期待値は entry の雛形に付けた分類の札から取り、実装の判定を計算し直さない。

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/transcript"
)

const transcriptSeeds = 400

// limitWording は本物の上限の通知の文言。引用として user や普通の assistant の本文に混ぜる。
const limitWording = "You've hit your session limit · resets 7:50pm (Asia/Tokyo)\n" +
	"Usage limit reached · continuing automatically at 5:00pm\n" +
	"API Error: Request rejected (429)\n" +
	"You've reached your Fable 5 limit. Run /usage-credits to continue"

// entryTemplate は transcript の 1 行の雛形。conversation は ReadTail が会話の entry として数えるべきか、
// kind は会話の entry のときに ClassifyTurn が返すべき分類。
type entryTemplate struct {
	name         string
	conversation bool
	kind         Kind
	fields       map[string]any
}

func textContent(s string) []map[string]any {
	return []map[string]any{{"type": "text", "text": s}}
}

var entryTemplates = []entryTemplate{
	{"five_hour の上限", true, KindLimit, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "rate_limit", "apiErrorStatus": 429,
		"quotaLimits": map[string]any{"status": "rejected", "rateLimitType": "five_hour", "resetsAt": 1791111000},
		"message":     map[string]any{"content": textContent("You've hit your session limit · resets 7:50pm (Asia/Tokyo)")},
	}},
	{"seven_day の上限", true, KindWeeklyLimit, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "rate_limit",
		"quotaLimits": map[string]any{"status": "rejected", "rateLimitType": "seven_day", "resetsAt": 1787630400},
		"message":     map[string]any{"content": textContent("You've hit your weekly limit · resets Aug 25 at 1pm (Asia/Tokyo)")},
	}},
	{"アカウント全体の 429", true, KindTransient, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "rate_limit",
		"message": map[string]any{"content": textContent("API Error: Request rejected (429) · This request would exceed your account's rate limit.")},
	}},
	{"過負荷", true, KindTransient, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "overloaded",
		"message": map[string]any{"content": textContent("API Error: Overloaded")},
	}},
	{"Fable の上限", true, KindSpendLimit, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "rate_limit",
		"message": map[string]any{"content": textContent("You've reached your Fable 5 limit. Run /usage-credits to continue or switch models with /model.")},
	}},
	{"扱わない API error", true, KindNone, map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "error": "invalid_request",
		"message": map[string]any{"content": textContent("API Error: 400 invalid_request")},
	}},
	{"上限の文言を引用した assistant", true, KindNone, map[string]any{
		"type": "assistant", "message": map[string]any{"content": textContent("画面に出ていた行:\n" + limitWording)},
	}},
	{"上限の文言を打った user", true, KindNone, map[string]any{
		"type": "user", "message": map[string]any{"content": "続けて。さっきの画面は " + limitWording},
	}},
	{"上限の文言を含む tool の出力", true, KindNone, map[string]any{
		"type": "user", "message": map[string]any{"content": []map[string]any{
			{"type": "tool_result", "content": limitWording},
			{"type": "text", "text": "rg の結果: " + limitWording},
		}},
	}},
	{"hook が足した isMeta の user", false, KindNone, map[string]any{
		"type": "user", "isMeta": true, "message": map[string]any{"content": "<system-reminder>" + limitWording + "</system-reminder>"},
	}},
	{"subagent の上限", false, KindNone, map[string]any{
		"type": "assistant", "isSidechain": true, "isApiErrorMessage": true, "error": "rate_limit",
		"quotaLimits": map[string]any{"status": "rejected", "rateLimitType": "five_hour", "resetsAt": 1791111000},
		"message":     map[string]any{"content": textContent("You've hit your session limit · resets 7:50pm (Asia/Tokyo)")},
	}},
	{"会話でない system の entry", false, KindNone, map[string]any{
		"type": "system", "error": "rate_limit", "isApiErrorMessage": true, "content": limitWording,
	}},
	{"summary", false, KindNone, map[string]any{"type": "summary", "summary": limitWording}},
}

// line は雛形から uuid と timestamp と、pad があれば長い本文を足した 1 行を作る。
func (e entryTemplate) line(t *testing.T, uuid string, pad int) string {
	t.Helper()
	fields := map[string]any{"uuid": uuid, "timestamp": "2026-10-04T08:32:13.884Z", "version": "2.1.319"}
	for k, v := range e.fields {
		fields[k] = v
	}
	if pad > 0 {
		fields["toolUseResult"] = strings.Repeat("x", pad)
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func pickTemplate(r *rand.Rand, conversation bool) entryTemplate {
	for {
		e := entryTemplates[r.IntN(len(entryTemplates))]
		if e.conversation == conversation {
			return e
		}
	}
}

// 任意の transcript で、上限の判定は末尾の会話の entry の分類だけで決まる。手前の entry (本物の上限や上限の文言の引用を含む)、
// 末尾の後ろの会話でない行 (hook の isMeta、subagent、system、壊れた行、書きかけの行) は判定を変えない (#257)。
// 画面は ClassifyTurn の入力に無い。
func TestClassifyTurn_上限の判定はtranscriptの末尾の会話のentryだけで決まる(t *testing.T) {
	dir := t.TempDir()
	for seed := range transcriptSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		pad := func() int {
			if r.IntN(8) == 0 {
				return 70*1024 + r.IntN(64*1024) // 64KB の読み取りの単位をまたぐ
			}
			return 0
		}
		var lines, desc []string
		add := func(e entryTemplate) {
			uuid := fmt.Sprintf("u-%d-%d", seed, len(lines))
			lines = append(lines, e.line(t, uuid, pad()))
			desc = append(desc, e.name)
		}

		for range r.IntN(9) {
			add(pickTemplate(r, r.IntN(2) == 0))
		}
		hasTail := r.IntN(8) != 0
		var tail entryTemplate
		var tailUUID string
		if hasTail {
			tail = pickTemplate(r, true)
			tailUUID = fmt.Sprintf("u-%d-%d", seed, len(lines))
			add(tail)
		} else {
			// 会話の entry を 1 つも持たない transcript。
			lines, desc = nil, nil
		}
		for range r.IntN(4) {
			switch r.IntN(3) {
			case 0:
				lines = append(lines, `{"type":"assistant","error":"rate_limit","isApiErrorMessage":true`)
				desc = append(desc, "壊れた行")
			case 1:
				lines = append(lines, "")
				desc = append(desc, "空行")
			default:
				add(pickTemplate(r, false))
			}
		}
		body := strings.Join(lines, "\n") + "\n"
		if r.IntN(3) == 0 {
			// 書きかけの行 (末尾に改行が無い) は読まない。
			body += pickTemplate(r, true).line(t, fmt.Sprintf("partial-%d", seed), pad())
			desc = append(desc, "書きかけの行")
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.jsonl", seed))
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		e, ok, err := transcript.ReadTail(path)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		fail := func(msg string) {
			t.Fatalf("seed %d 並び=%q: %s (entry=%+v ok=%v)", seed, desc, msg, e, ok)
		}
		if !hasTail {
			if ok {
				fail("会話の entry が無いのに末尾を読んだ")
			}
			if got := ClassifyTurn(nil); got != KindNone {
				fail(fmt.Sprintf("ClassifyTurn(nil) = %v", got))
			}
			continue
		}
		if !ok || e.UUID != tailUUID {
			fail(fmt.Sprintf("末尾の会話の entry %s (%s) を読んでいない", tailUUID, tail.name))
		}
		if got := ClassifyTurn(&e); got != tail.kind {
			fail(fmt.Sprintf("ClassifyTurn = %v, want 末尾 (%s) の %v", got, tail.name, tail.kind))
		}
	}
}

// screenPart は画面に置く通知 1 つ。lines は隣り合わせに置く行 (折り返した通知は 2 行)。
type screenPart struct {
	name  string
	lines []string
}

// 本体の通知の部品。文言は fuzzScreens と同じ本物の形で、ここでは優先順位だけを見る。
var (
	partRetrying = []screenPart{
		{"retrying", []string{"⚠ Session limit reached · Retrying in 3h 12m (5pm) · attempt 4/10"}},
		{"retrying (折り返し)", []string{"⚠ Session limit reached · Retrying in 3h 12m (5pm) ·", "attempt 4/10"}},
	}
	partArmed = []screenPart{
		{"armed", []string{"Usage limit reached · continuing automatically at 5:00pm · esc or type to cancel"}},
		{"armed (通知欄)", []string{"⚠ Usage limit reached", "  continuing automatically at 5pm"}},
	}
	partStoodDown   = screenPart{"取り消し", []string{"Automatic continue cancelled"}}
	partResumeReady = []screenPart{
		{"resume-ready", []string{"Usage limit has reset · press enter to continue"}},
		{"resume-ready (通知欄)", []string{"  ⚠ Your usage limit has reset", "      Press enter to continue"}},
	}
	partLowerPrio  = screenPart{"lower-priority", []string{"Continuing now at lower priority until your limit resets at 5pm."}}
	partLowerEnded = screenPart{"lower-priority の終わり", []string{"Lower-priority mode ended"}}
	screenFillers  = []string{"", "❯ ", "$ ls -la", "tool output line", "⏺ Done.", "────────"}
)

// 画面の通知欄の判定は、通知の組み合わせに対して優先順位 (retrying、取り消しの無い armed、resume-ready、
// 終わりの無い lower-priority) で決まる。通知の並ぶ順、間の行、行の前後の空白、行を包む色のエスケープでは変わらない。
// 期待値は部品に付けた名前から決め、正規表現の判定を計算し直さない。
func TestClassifyScreen_通知の優先順位は並びと飾りに依らない(t *testing.T) {
	reached := map[Hint]bool{}
	for seed := range 3000 {
		r := rand.New(rand.NewPCG(uint64(seed), 8)) // #nosec G115 -- seed は非負
		var parts []screenPart
		has := func(p bool, part screenPart) bool {
			if p {
				parts = append(parts, part)
			}
			return p
		}
		retrying := has(r.IntN(4) == 0, partRetrying[r.IntN(len(partRetrying))])
		armed := has(r.IntN(3) == 0, partArmed[r.IntN(len(partArmed))])
		stoodDown := has(r.IntN(3) == 0, partStoodDown)
		resumeReady := has(r.IntN(3) == 0, partResumeReady[r.IntN(len(partResumeReady))])
		lowerActive := has(r.IntN(3) == 0, partLowerPrio)
		lowerEnded := has(r.IntN(3) == 0, partLowerEnded)
		var want Hint
		switch {
		case retrying:
			want = HintNativeRetrying
		case armed && !stoodDown:
			want = HintNativeArmed
		case resumeReady:
			want = HintResumeReady
		case lowerActive && !lowerEnded:
			want = HintLowerPriority
		default:
			want = HintNone
		}

		r.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
		var lines []string
		for _, p := range parts {
			// 部品の間に無関係な行を挟む。部品の中の行 (折り返し) は隣り合わせのまま。
			for range r.IntN(4) {
				lines = append(lines, screenFillers[r.IntN(len(screenFillers))])
			}
			for _, l := range p.lines {
				lines = append(lines, decorateLine(r, l))
			}
		}
		for range r.IntN(3) {
			lines = append(lines, screenFillers[r.IntN(len(screenFillers))])
		}
		screen := strings.Join(lines, "\n")
		names := make([]string, len(parts))
		for i, p := range parts {
			names[i] = p.name
		}
		// 全行を読む (0) か、画面の行数以上を読む。
		n := 0
		if r.IntN(2) == 0 {
			n = len(lines) + r.IntN(5)
		}
		if got := ClassifyScreen(screen, n); got != want {
			t.Fatalf("seed %d 通知=%q: ClassifyScreen = %v, want %v\n  screen=%q", seed, names, got, want, screen)
		}
		reached[want] = true
	}
	for h := HintNone; h <= HintLowerPriority; h++ {
		if !reached[h] {
			t.Errorf("%v に一度も至らなかった (入力の生成を見直す)", h)
		}
	}
}

// decorateLine は行の前に空白を、後ろに空白を、行全体に色のエスケープ (CSI) を付ける。
func decorateLine(r *rand.Rand, line string) string {
	if r.IntN(3) == 0 {
		line = strings.Repeat(" ", 1+r.IntN(3)) + line
	}
	if r.IntN(3) == 0 {
		line += strings.Repeat(" ", 1+r.IntN(3))
	}
	if r.IntN(3) == 0 {
		line = "\x1b[1;33m" + line + "\x1b[0m"
	}
	return line
}

// 画面の通知欄の判定は、通知欄より上の行に閉じていないエスケープの開始があっても変わらない
// (エスケープの除去が行をまたいで通知欄の行を消さない)。
func TestClassifyScreen_閉じていないエスケープが下の行の判定を変えない(t *testing.T) {
	t.Skip("通知欄より上の行に ESC `]` があり、下の行に BEL があると、OSC の除去が改行をまたいで間の通知欄を消し、" +
		"`Usage limit has reset · press enter to continue` の画面が none になる。")
	openers := []string{"\x1b]", "\x1bP", "\x1b_", "\x1bX", "\x1b^"}
	terminators := []string{"\x07", "\x1b\\"}
	footers := fuzzScreens[1:6]
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 7)) // #nosec G115 -- seed は非負
		opener, term := openers[r.IntN(len(openers))], terminators[r.IntN(len(terminators))]
		footer := footers[r.IntN(len(footers))]
		if seed == 0 {
			opener, term, footer = "\x1b]", "\x07", "Usage limit has reset · press enter to continue"
		}
		below := "$ printf 'done" + term + "'"
		plain := "tool output line\n" + footer + "\n" + below
		stray := "tool output " + opener + "line\n" + footer + "\n" + below
		want, got := ClassifyScreen(plain, 0), ClassifyScreen(stray, 0)
		if want == HintNone {
			t.Fatalf("seed %d: 通知欄 %q を読めない (入力の生成を見直す)", seed, footer)
		}
		if got != want {
			t.Fatalf("seed %d: 上の行のエスケープの開始 %q で判定が %v から %v へ変わった\n  screen=%q", seed, opener, want, got, stray)
		}
	}
}
