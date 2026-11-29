package worklog

// 記録の不変条件 (models/work の Work.tla の HumanSubjectKept、EndedStays、NoLostUpdate) を、実物の Store へ hook の入力と
// `work set` を goroutine で交錯させて確かめる。モデルは lock の中で読んでから自分の欄だけを書く形 (Locked) で holds に
// なるので、実装が同じ形かをここで見る。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
)

const (
	workTraces  = 60
	workPrompts = 6
)

// 打った文と貼り付け (Claude Code の包み) を任意に並べた prompt の題は、包みを剥いた並びの最初の空でない行になり、
// 貼り付けの開きのタグで始まらない (#664)。peer の delivery の包みの中でも同じ。
func TestSubjectOf_貼り付けを並べたpromptの題は包みのタグにならない(t *testing.T) {
	typedLines := []string{"", "   ", "このログを見て", "  前後に 空白  ", "これを直して"}
	pastedLines := []string{"", "  ", "# 依頼: 直す", "ERROR foo", "本文\tの続き", `<pasted_content id="ab12">`, `<pasted_content id="10e7">中身`}
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		var prompt strings.Builder
		var lines []string // 包みを剥いた並びの行 (中身は Claude Code が逃がした形)
		typedLast := false
		for range 1 + r.IntN(4) {
			if r.IntN(2) == 0 {
				line := typedLines[r.IntN(len(typedLines))]
				if typedLast {
					prompt.WriteString("\n")
				}
				prompt.WriteString(line)
				lines = append(lines, line)
				typedLast = true
				continue
			}
			id := fmt.Sprintf("%04x", r.IntN(1<<16))
			var content []string
			for range 1 + r.IntN(3) {
				line := strings.ReplaceAll(pastedLines[r.IntN(len(pastedLines))], "<pasted_content", `<\pasted_content`)
				content = append(content, line)
				lines = append(lines, line)
			}
			fmt.Fprintf(&prompt, "\n<pasted_content id=%q>\n%s\n</pasted_content id=%q>\n", id, strings.Join(content, "\n"), id)
			typedLast = false
		}
		text := prompt.String()
		if r.IntN(3) == 0 {
			text = "<cross-session-message from=\"uds:/tmp/cc-socks/1.sock\">\n" + text + "\n</cross-session-message>"
		}
		want := ""
		for _, line := range lines {
			if want = strings.Join(strings.Fields(line), " "); want != "" {
				break
			}
		}
		got := subjectOf(text)
		if strings.HasPrefix(got, "<pasted_content") || strings.HasPrefix(got, "</pasted_content") {
			t.Fatalf("seed %d: 題 %q が貼り付けの包みのタグで始まる\n  prompt: %q", seed, got, text)
		}
		if got != want {
			t.Fatalf("seed %d: 題 = %q, want %q\n  prompt: %q", seed, got, want, text)
		}
	}
}

func TestIngest_不変条件を乱択の交錯で破らない(t *testing.T) {
	for seed := range workTraces {
		r := rand.New(rand.NewPCG(uint64(seed), 7)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "最初"`), now)

		// 交錯させる書き込み: prompt の hook、Stop の hook、companion の work set、人の work set、SessionEnd。
		type step func() error
		var steps []step
		prompts := 1
		for range 1 + r.IntN(workPrompts) {
			prompts++
			steps = append(steps, func() error { _, err := s.Ingest(hook("UserPromptSubmit", `"prompt": "次"`), now); return err })
			steps = append(steps, func() error { _, err := s.Ingest(hook("Stop", `"last_assistant_message": "済"`), now); return err })
		}
		steps = append(steps, func() error { _, err := s.Set("s1", Change{Inferred: new("推定")}, now); return err })
		steps = append(steps, func() error { _, err := s.Set("s1", Change{Subject: new("人の題")}, now); return err })
		steps = append(steps, func() error { _, err := s.Ingest(hook("SessionEnd", `"reason": "other"`), now); return err })
		r.Shuffle(len(steps), func(i, j int) { steps[i], steps[j] = steps[j], steps[i] })

		var ready, done sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, len(steps))
		for _, st := range steps {
			ready.Add(1)
			done.Go(func() {
				ready.Done()
				<-start
				if err := st(); err != nil {
					errs <- err
				}
			})
		}
		ready.Wait()
		close(start)
		done.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("seed %d: %v", seed, err)
		}

		got := mustGet(t, s, "s1")
		if got.Turns != prompts {
			t.Errorf("seed %d: NoLostUpdate: turns = %d, want %d", seed, got.Turns, prompts)
		}
		if got.Subject != "人の題" || got.Origin != OriginHuman {
			t.Errorf("seed %d: HumanSubjectKept: subject = %q (%s)", seed, got.Subject, got.Origin)
		}
		if !Ended(got) {
			t.Errorf("seed %d: EndedStays: ended が消えた", seed)
		}
		if got.Inferred != "推定" || got.Summary != "済" {
			t.Errorf("seed %d: inferred = %q, summary = %q", seed, got.Inferred, got.Summary)
		}
	}
}
