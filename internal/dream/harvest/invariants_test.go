package harvest

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/policy"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// randomPIIRules は a、b、c の文字だけで書いた literal の規則を作る。replacement が当たってよいのは、自分より先に
// 当てる規則の pattern だけにする。自分か後の規則の pattern に当たる replacement は、伏せ方によらず当たったまま
// 残る (a→b と b→a の組) ので作らない。
func randomPIIRules(r *rand.Rand) []policy.PIIRule {
	word := func(minLen, maxLen int) string {
		n := minLen + r.IntN(maxLen-minLen+1)
		var b strings.Builder
		for range n {
			b.WriteByte("abc"[r.IntN(3)])
		}
		return b.String()
	}
	var rules []policy.PIIRule
	want := 1 + r.IntN(3)
	for i := 0; len(rules) < want; i++ {
		pat := word(1, 3)
		repl := word(1, 3)
		if r.IntN(3) == 0 {
			repl = "X"
		}
		if strings.Contains(repl, pat) || slices.ContainsFunc(rules, func(prev policy.PIIRule) bool {
			return strings.Contains(prev.Replacement, pat)
		}) {
			continue
		}
		rules = append(rules, policy.PIIRule{Name: fmt.Sprintf("r%d", i), Pattern: pat, Replacement: repl})
	}
	return rules
}

// 伏せた後の文字列は、規約のどの規則の pattern にも当たらない。
func TestMasker_伏せた後の文字列はどの規則にも当たらない(t *testing.T) {
	check := func(t *testing.T, rules []policy.PIIRule, text string) {
		t.Helper()
		m, err := newMasker(rules)
		if err != nil {
			t.Fatalf("newMasker(%+v): %v", rules, err)
		}
		got := m.mask(text)
		for _, rule := range rules {
			if regexp.MustCompile(rule.Pattern).MatchString(got) {
				t.Fatalf("rules=%+v text=%q: mask の結果 %q が規則 %s の pattern %q に当たる", rules, text, got, rule.Name, rule.Pattern)
			}
		}
	}
	check(t, []policy.PIIRule{
		{Name: "digits", Pattern: `\d{3}`, Replacement: "X"},
		{Name: "foo", Pattern: `foo`, Replacement: "123"},
	}, "foo")
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		rules := randomPIIRules(r)
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteByte("abc "[r.IntN(4)])
		}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, rules, b.String()) })
	}
}

// 規約の PII の規則は、記録の発言の欄と skill 名 (skills_invoked、invoked_skill) に効く。cwd と cwd_project は
// mine が project を引く鍵なので伏せない。
func TestScanSessionFile_PIIの規則は発言の欄とskill名に効く(t *testing.T) {
	for seed := range 50 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		name := []string{"jane", "MEM-12345", "acme"}[r.IntN(3)]
		rules := []policy.PIIRule{{Name: "who", Pattern: regexp.QuoteMeta(name), Replacement: "[WHO]"}}
		m, err := newMasker(rules)
		if err != nil {
			t.Fatal(err)
		}
		cwd := "/Users/" + name + "/src/x"
		skill := name + "-tools"
		sid := fmt.Sprintf("s%d", seed)
		ts := "2026-07-19T10:00:00+09:00"
		user := func(text string) string {
			q, _ := json.Marshal(text)
			return `{"type":"user","sessionId":"` + sid + `","cwd":` + strconv.Quote(cwd) + `,"timestamp":"` + ts +
				`","message":{"content":` + string(q) + `}}`
		}
		path := writeJSONLTest(t, t.TempDir(), sid+".jsonl", []string{
			user("まとめて " + name),
			assistantSkillLine(sid, ts, skill),
			user("そうじゃなくて " + name),
		})
		rec, err := scanSessionFile(path, m)
		if err != nil || rec == nil {
			t.Fatalf("seed=%d: scanSessionFile = %+v, %v", seed, rec, err)
		}
		if rec.CWD != cwd {
			t.Fatalf("seed=%d: cwd が %q (鍵なので伏せずに %q のまま残す)", seed, rec.CWD, cwd)
		}
		rec.CWD, rec.CWDProject = "", ""
		out, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), name) {
			t.Fatalf("seed=%d rule=%q: 記録に伏せる対象が残る: %s", seed, name, out)
		}
	}
}

// transcriptLine は 1 行分の entry を json.Marshal で組む。
func transcriptLine(t *testing.T, entry map[string]any) string {
	t.Helper()
	b, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// randomUserText は a、b、c、空白、非 ASCII、feedback の語を混ぜた text を引く。# や @ は使わない
// (meta の判定と組み込みの PII の規則に当てないため)。
func randomUserText(r *rand.Rand, maxRunes int) string {
	parts := []string{"a", "b", "c", " ", "あ", "日", "やめて", "却下", "そうじゃなくて"}
	var b strings.Builder
	n := r.IntN(maxRunes + 1)
	for utf8.RuneCountInString(b.String()) < n {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	return b.String()
}

// 記録の user_prompts、feedback_signals.quote、failed_invocations.user_reaction は伏せた後の text から作り、
// 規則の pattern に当たる文字列を含まない。件数と長さは上限 (prompt 10 件・各 200 rune、quote 300 rune、
// reaction 200 rune) に収まる。
// 規則の replacement は pattern と text に現れない文字だけで作る。伏せた後に pattern が残れば、その欄は伏せる前の
// text から作られている。
func TestScanSessionFile_記録の発言の欄は伏せた後のtextから上限の内で作る(t *testing.T) {
	const sid = "s"
	const ts = "2026-07-19T10:00:00+09:00"
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 5)) // #nosec G115 -- seed は非負
		var rules []policy.PIIRule
		for i := range 1 + r.IntN(3) {
			var p strings.Builder
			for range 1 + r.IntN(3) {
				p.WriteByte("abc"[r.IntN(3)])
			}
			rules = append(rules, policy.PIIRule{Name: fmt.Sprintf("r%d", i), Pattern: p.String(), Replacement: "[" + "XYZ"[i:i+1] + "]"})
		}
		m, err := newMasker(rules)
		if err != nil {
			t.Fatal(err)
		}
		user := func(text string) string {
			var content any = text
			if r.IntN(2) == 0 {
				content = []map[string]string{{"type": "text", "text": text}, {"type": "tool_result", "text": "abc"}}
			}
			return transcriptLine(t, map[string]any{
				"type": "user", "sessionId": sid, "cwd": "/w", "timestamp": ts, "message": map[string]any{"content": content},
			})
		}
		skill := func(name string) string {
			return transcriptLine(t, map[string]any{
				"type": "assistant", "sessionId": sid, "timestamp": ts,
				"message": map[string]any{"content": []map[string]any{{"type": "tool_use", "name": "Skill", "input": map[string]string{"skill": name}}}},
			})
		}
		// skill の直後に feedback の発言を置き、quote と user_reaction が必ずできるようにする。
		lines := []string{skill("s0"), user("却下 " + randomUserText(r, 450))}
		for i := range r.IntN(20) {
			if r.IntN(3) == 0 {
				lines = append(lines, skill(fmt.Sprintf("s%d", i)))
				continue
			}
			lines = append(lines, user(randomUserText(r, 450)))
		}
		path := writeJSONLTest(t, t.TempDir(), sid+".jsonl", lines)
		rec, err := scanSessionFile(path, m)
		if err != nil || rec == nil {
			t.Fatalf("seed=%d: scanSessionFile = %+v, %v", seed, rec, err)
		}
		if len(rec.FeedbackSignals) == 0 || len(rec.FailedInvocations) == 0 {
			t.Fatalf("seed=%d: feedback の欄ができていない: %+v", seed, rec)
		}
		checkField := func(field, s string, limit int) {
			t.Helper()
			if n := utf8.RuneCountInString(s); n > limit {
				t.Fatalf("seed=%d rules=%+v: %s が %d rune (上限 %d): %q", seed, rules, field, n, limit, s)
			}
			for _, rule := range rules {
				if strings.Contains(s, rule.Pattern) {
					t.Fatalf("seed=%d rules=%+v: %s %q が規則 %s の pattern %q を含む", seed, rules, field, s, rule.Name, rule.Pattern)
				}
			}
		}
		if len(rec.UserPrompts) > maxUserPrompts {
			t.Fatalf("seed=%d: user_prompts が %d 件 (上限 %d)", seed, len(rec.UserPrompts), maxUserPrompts)
		}
		for _, p := range rec.UserPrompts {
			checkField("user_prompts", p, 200)
		}
		for _, f := range rec.FeedbackSignals {
			checkField("feedback_signals.quote", f.Quote, 300)
		}
		for _, f := range rec.FailedInvocations {
			checkField("failed_invocations.user_reaction", f.UserReaction, 200)
		}
	}
}

// harvestedIDs は state の harvest 配下の全ファイルから session_id を集める。
func harvestedIDs(t *testing.T, fsys statefs.FS, stateDir string) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	files, err := afero.Glob(fsys, filepath.Join(stateDir, "harvest", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := afero.ReadFile(fsys, f)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
			var rec record.Record
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			ids[rec.SessionID] = true
		}
	}
	return ids
}

// newSession は projects 配下に 1 セッションを書き、mtime を now から age だけ戻す。
func newSession(t *testing.T, projectsDir, sid string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(projectsDir, "-Users-x-workspace")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := writeJSONLTest(t, dir, sid+".jsonl", []string{
		normalUserLine(sid, "2026-07-19T10:00:00+09:00", "スタンドアップやって"),
	})
	mt := time.Now().Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
	return path
}

// --incremental で読めなかったセッションは、読めるようになれば次の --incremental で拾われる。
func TestRun_読めなかったセッションは次のincrementalで拾われる(t *testing.T) {
	for seed := range 5 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		projectsDir := t.TempDir()
		fsys := statefsmem.New()
		stateDir := "/state"
		age := time.Duration(1+r.IntN(48)) * time.Hour
		path := newSession(t, projectsDir, "unreadable", age)
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatal(err)
		}
		if f, err := os.Open(path); err == nil { // #nosec G304 -- テストの一時ファイル
			_ = f.Close()
			t.Fatal("権限を外しても開けるので、読めない状態を作れない")
		}
		opts := Opts{FS: fsys, ProjectsDir: projectsDir, StateDir: stateDir, Days: 14, Incremental: true}
		if _, err := Run(opts); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(opts); err != nil {
			t.Fatal(err)
		}
		if !harvestedIDs(t, fsys, stateDir)["unreadable"] {
			t.Fatalf("seed=%d age=%s: 読めるようになったセッションが 2 回目の --incremental で拾われない", seed, age)
		}
	}
}

// 1 行が scanner の上限を超える transcript は何回読んでも同じなので、その行だけを飛ばして残りを記録にする。
// 読めないセッションとして数えず、--incremental の LastRunTS は進む (#781)。
func TestRun_上限を超える行のあるセッションは残りを拾いLastRunTSを進める(t *testing.T) {
	projectsDir := t.TempDir()
	fsys := statefsmem.New()
	stateDir := "/state"
	dir := filepath.Join(projectsDir, "-Users-x-workspace")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	huge := normalUserLine("longline", "2026-07-19T10:00:30+09:00", strings.Repeat("a", maxLineBytes+1))
	writeJSONLTest(t, dir, "longline.jsonl", []string{
		normalUserLine("longline", "2026-07-19T10:00:00+09:00", "上限を超える行の前"),
		huge,
		normalUserLine("longline", "2026-07-19T10:01:00+09:00", "上限を超える行の後"),
	})
	opts := Opts{FS: fsys, ProjectsDir: projectsDir, StateDir: stateDir, Days: 100000, Incremental: true}
	if _, err := Run(opts); err != nil {
		t.Fatal(err)
	}
	if !harvestedIDs(t, fsys, stateDir)["longline"] {
		t.Fatal("上限を超える行のあるセッションが拾われない")
	}
	state, err := loadState(fsys, stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if state.LastRunTS == "" {
		t.Fatal("LastRunTS が進まない (次の --incremental が全セッションを読み直す)")
	}
}

// --incremental は、前回の走査より後に置かれたセッションを拾う (mtime を保ったまま書き戻したものを含む)。
func TestRun_前回の走査より後に置いたセッションをincrementalで拾う(t *testing.T) {
	for seed := range 5 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		projectsDir := t.TempDir()
		fsys := statefsmem.New()
		stateDir := "/state"
		opts := Opts{FS: fsys, ProjectsDir: projectsDir, StateDir: stateDir, Days: 14, Incremental: true}
		if _, err := Run(opts); err != nil {
			t.Fatal(err)
		}
		age := time.Duration(1+r.IntN(48)) * time.Hour
		newSession(t, projectsDir, "restored", age)
		if _, err := Run(opts); err != nil {
			t.Fatal(err)
		}
		if !harvestedIDs(t, fsys, stateDir)["restored"] {
			t.Fatalf("seed=%d age=%s: 前回の走査の後に置いたセッションが拾われない", seed, age)
		}
	}
}

// detachSetting は pflag の bool flag の読み方で、args が detach の flag を最後にどの値へ決めるかを返す。
func detachSetting(args []string) bool {
	on := false
	name := strings.TrimPrefix(DetachFlag, "--")
	for _, a := range args {
		if a == "--"+name {
			on = true
			continue
		}
		if v, ok := strings.CutPrefix(a, "--"+name+"="); ok {
			if b, err := strconv.ParseBool(v); err == nil {
				on = b
			}
		}
	}
	return on
}

// detach で起こす子の引数は、detach の flag を有効にしない (子が子を起こし続けない)。
func TestChildArgs_子の引数はdetachを有効にしない(t *testing.T) {
	pool := []string{
		"--detach", "--detach=true", "--detach=1", "--detach=t", "--detach=TRUE", "--detach=false", "--detach=0",
		"--incremental", "-v", "--days=3", "--project-glob=x",
	}
	check := func(t *testing.T, args []string) {
		t.Helper()
		if detachSetting(childArgs(args)) {
			t.Fatalf("args=%q: 子の引数 %q が detach を有効にする", args, childArgs(args))
		}
	}
	check(t, []string{"dream", "harvest", "--detach=true"})
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		args := []string{"dream", "harvest"}
		for range 1 + r.IntN(4) {
			args = append(args, pool[r.IntN(len(pool))])
		}
		check(t, args)
	}
}
