package worklog

// 記録の不変条件 (models/work の Work.tla の HumanSubjectKept、EndedStays、NoLostUpdate) を、実物の Store へ hook の入力と
// `work set` を goroutine で交錯させて確かめる。モデルは lock の中で読んでから自分の欄だけを書く形 (Locked) で holds に
// なるので、実装が同じ形かをここで見る。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

// 終了の確認を通った後に、同じ session ID のセッション (resume) が記録を書いたら、Dismiss はその記録を消さない。
func TestDismiss_終了の確認の後に書かれた記録を消さない(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "最初"`), now)
	exited := func(string, time.Time) error {
		_, err := s.Ingest(hook("UserPromptSubmit", `"prompt": "続き"`), now.Add(time.Minute))
		return err
	}
	if err := s.Dismiss("s1", exited); err != nil {
		t.Fatalf("Dismiss() error = %v", err)
	}
	if got, ok := s.Get("s1"); !ok || got.Turns != 2 {
		t.Fatalf("終了の確認の後に resume が書いた作業の記録が消えた (%+v, %v)", got, ok)
	}
}

// 保持期間を過ぎた記録を Prune が消すのと同じ時に hook が同じセッションの記録を書いても、hook の書き込みは失われない。
// Prune が mtime を読んでから消すまでを lock の中で行うので、どちらが先でも hook の書いた記録が残る (#796)。
func TestPrune_同時に書き直された記録を消さない(t *testing.T) {
	at := time.Now()
	old := at.Add(-Retention - time.Hour)
	for seed := range 300 {
		s := memStore()
		mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "古い入力"`), old)
		if err := s.FS.Chtimes(filepath.Join(s.Dir, "s1.json"), old, old); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var pruneErr, ingestErr error
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, pruneErr = s.Prune(at)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, ingestErr = s.Ingest(hook("UserPromptSubmit", `"prompt": "新しい入力"`), at)
		}()
		close(start)
		wg.Wait()
		if pruneErr != nil || ingestErr != nil {
			t.Fatalf("seed %d: Prune の error = %v、Ingest の error = %v", seed, pruneErr, ingestErr)
		}
		rec, ok := s.Get("s1")
		if !ok {
			t.Fatalf("seed %d: hook が書き直した記録を Prune が消した", seed)
		}
		if rec.PromptedAt == nil || !rec.PromptedAt.Equal(at) {
			t.Fatalf("seed %d: 残った記録が hook の書き込みではない (prompted_at %v)", seed, rec.PromptedAt)
		}
	}
}

// PR を作ったコマンドの出力から記録に足す PR は、そのコマンドが作った PR だけ。同じ Bash の呼び出しで続けた別のコマンドが
// 出した PR の URL は足さない。
func TestIngest_PRを作ったコマンドの出力からはそのPRだけを足す(t *testing.T) {
	others := []string{"gh pr view 12 --json url -q .url", "gh pr list --json url -q '.[].url'", "echo https://github.com/o/r/pull/12"}
	seps := []string{"; ", " && ", "\n"}
	for seed := range 60 {
		r := rand.New(rand.NewPCG(uint64(seed), 36)) // #nosec G115 -- seed は非負
		s := memStore()
		mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "PR を出す"`), now)
		created := fmt.Sprintf("https://github.com/o/r/pull/%d", 100+r.IntN(100))
		command := "gh pr create --fill" + seps[r.IntN(len(seps))] + others[r.IntN(len(others))]
		stdout := created + "\nhttps://github.com/o/r/pull/12\n"
		input := hook("PostToolUse", `"tool_name": "Bash"`, fmt.Sprintf(`"tool_input": {"command": %q}`, command), fmt.Sprintf(`"tool_response": {"stdout": %q}`, stdout))
		mustIngest(t, s, input, now)
		want := "pr:o/r#" + strings.TrimPrefix(created, "https://github.com/o/r/pull/")
		if got := mustGet(t, s, "s1").Prs; len(got) != 1 || got[0] != want {
			t.Fatalf("seed %d: command %q、stdout %q の prs = %v, want [%s]", seed, command, stdout, got, want)
		}
	}
}

// hook の process がどの順で lock を取っても、記録の updated_at は書き込みの順に戻らない (書いた hook の時刻の最大になる)。
func TestIngest_updated_atは書き込みの順に戻らない(t *testing.T) {
	events := []string{"UserPromptSubmit", "Stop"}
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 38)) // #nosec G115 -- seed は非負
		s := memStore()
		mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "最初"`), now)
		latest := now
		var order []string
		for range 2 + r.IntN(4) {
			at := now.Add(time.Duration(r.IntN(60)) * time.Second)
			event := events[r.IntN(len(events))]
			order = append(order, fmt.Sprintf("%s@%s", event, at.Format("04:05")))
			mustIngest(t, s, hook(event, `"prompt": "次"`, `"last_assistant_message": "済"`), at)
			if at.After(latest) {
				latest = at
			}
			if got := mustGet(t, s, "s1").UpdatedAt; !got.Equal(latest) {
				t.Fatalf("seed %d (%v): updated_at = %s, want 書いた hook の時刻の最大 %s", seed, order, got.Format("04:05"), latest.Format("04:05"))
			}
		}
	}
}

func TestIngest_不変条件を乱択の交錯で破らない(t *testing.T) {
	for seed := range workTraces {
		r := rand.New(rand.NewPCG(uint64(seed), 7)) // #nosec G115 -- seed は非負
		s := memStore()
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
