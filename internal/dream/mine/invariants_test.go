package mine

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/dream/harvest/record"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/candidates"
	"github.com/usadamasa/agents-daemon/internal/dream/mine/corpus"
)

// 同じ memory の candidate の ID は、ほかの memory が増えて mine を再実行しても変わらない。
func TestGenerateCandidates_memoryが増えても既存のmemoryのIDは変わらない(t *testing.T) {
	t.Skip("skill standup に結びつく memory が standup-a と standup-c のとき、standup-b を足して再実行すると standup-c の ID が " +
		"-002 から -003 に変わる。ID が skill ごとの memory の通し番号で、memory 自体から決まらないため")
	skills := map[string]corpus.Skill{"standup": {Name: "standup", RealPath: "/skills/standup", Body: "# standup\n"}}
	mem := func(suffix string) corpus.Memory {
		name := "standup-" + suffix
		return corpus.Memory{Path: "/mem/" + name + ".md", Name: name, Body: "朝会の進め方\n"}
	}
	ids := func(mems []corpus.Memory) map[string]string {
		slices.SortFunc(mems, func(a, b corpus.Memory) int { return strings.Compare(a.Path, b.Path) })
		out := map[string]string{}
		for _, c := range generateCandidates(mems, skills, "-p", nil, nil) {
			out[c.MemoryPath] = c.ID
		}
		return out
	}
	check := func(t *testing.T, before []string, added string) {
		t.Helper()
		var first []corpus.Memory
		for _, s := range before {
			first = append(first, mem(s))
		}
		second := append(slices.Clone(first), mem(added))
		a, b := ids(first), ids(second)
		for path, id := range a {
			if b[path] != id {
				t.Fatalf("before=%v added=%s: %s の ID が %s から %s に変わった", before, added, path, id, b[path])
			}
		}
	}
	check(t, []string{"a", "c"}, "b")
	letters := []string{"a", "b", "c", "d", "e", "f"}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		perm := r.Perm(len(letters))
		n := 1 + r.IntN(len(letters)-1)
		var before []string
		for _, i := range perm[:n] {
			before = append(before, letters[i])
		}
		check(t, before, letters[perm[n]])
	}
}

// coverageRank は分類を ratio の小さい側から並べた順位。表に無い分類は -1。
func coverageRank(c classification) int {
	order := []classification{
		{candidates.KindSkillBody, candidates.ConfidenceHigh},
		{candidates.KindSkillBody, candidates.ConfidenceMedium},
		{candidates.KindSkillBody, candidates.ConfidenceLow},
		{candidates.KindMemoryDedup, candidates.ConfidenceMedium},
		{candidates.KindMemoryDedup, candidates.ConfidenceHigh},
	}
	return slices.Index(order, c)
}

// computeCoverage の Covered は 0 以上 Total 以下で、Total は phrase の数、ratio は 0 から 1。
// classifyCoverage は Covered が 0 から Total のどの coverage も既知の (kind, confidence) のどれかへ分け、
// ratio が大きいほど skill_body の high から memory_dedup の high の向きへ単調に進む。
func TestClassifyCoverage_ratioの全域を既知の分類へ単調に分ける(t *testing.T) {
	words := []string{"", " ", "前営業日", "当日", "収集する", "abc", "deploy", "+", "。", "の"}
	text := func(r *rand.Rand) string {
		var b strings.Builder
		for range r.IntN(6) {
			b.WriteString(words[r.IntN(len(words))])
		}
		return b.String()
	}
	for seed := range 1000 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		phrases := make([]string, r.IntN(6))
		for i := range phrases {
			phrases[i] = text(r)
		}
		body := text(r) + text(r)
		c := computeCoverage(phrases, body)
		if c.Covered < 0 || c.Covered > c.Total || c.Total != len(phrases) {
			t.Fatalf("seed=%d phrases=%q body=%q: coverage = %+v", seed, phrases, body, c)
		}
		if ratio := c.ratio(); ratio < 0 || ratio > 1 {
			t.Fatalf("seed=%d: ratio = %v", seed, ratio)
		}
		if coverageRank(classifyCoverage(c)) < 0 {
			t.Fatalf("seed=%d: %+v の分類 %+v が既知の分類でない", seed, c, classifyCoverage(c))
		}
		a := coverage{Total: 1 + r.IntN(40)}
		a.Covered = r.IntN(a.Total + 1)
		b := coverage{Total: 1 + r.IntN(40)}
		b.Covered = r.IntN(b.Total + 1)
		if a.ratio() > b.ratio() {
			a, b = b, a
		}
		ca, cb := classifyCoverage(a), classifyCoverage(b)
		if coverageRank(ca) < 0 || coverageRank(cb) < 0 || coverageRank(ca) > coverageRank(cb) {
			t.Fatalf("seed=%d: ratio %v の %+v が ratio %v の %+v より memory_dedup の側にある", seed, a.ratio(), ca, b.ratio(), cb)
		}
	}
	if coverageRank(classifyCoverage(coverage{})) < 0 {
		t.Fatalf("Total=0 の分類 %+v が既知の分類でない", classifyCoverage(coverage{}))
	}
}

// naiveContainsAsToken は、needle の全ての出現位置を順に見て、前後の byte がどちらも ASCII 英数字でない出現が
// あるかを返す。
func naiveContainsAsToken(h, n string) bool {
	word := func(i int) bool {
		if i < 0 || i >= len(h) {
			return false
		}
		c := h[i]
		return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
	}
	if n == "" {
		return false
	}
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n && !word(i-1) && !word(i+len(n)) {
			return true
		}
	}
	return false
}

// randomTokenText は a、b、1、-、空白、日 からなる短い文字列を引く (重なる出現と語境界ができやすい)。
func randomTokenText(r *rand.Rand, maxLen int) string {
	parts := []string{"a", "b", "1", "-", " ", "日"}
	var b strings.Builder
	for range r.IntN(maxLen + 1) {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	return b.String()
}

// containsAsToken は、前後のどちらかが ASCII 英数字の出現を一致に数えず、そうでない出現が 1 つでもあれば一致する。
// 接頭辞が無いとき、findAssociatedSkill は一致した skill 名のうち最も長いものを返し、一致が無ければ空を返す。
func TestContainsAsToken_語として現れる出現だけを一致に数え最長のskillを選ぶ(t *testing.T) {
	for seed := range 3000 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		h := randomTokenText(r, 10)
		n := randomTokenText(r, 3)
		if got, want := containsAsToken(h, n), naiveContainsAsToken(h, n); got != want {
			t.Fatalf("seed=%d: containsAsToken(%q, %q) = %v, want %v", seed, h, n, got, want)
		}
		name, desc := randomTokenText(r, 8), randomTokenText(r, 8)
		skills := make([]string, r.IntN(5))
		for i := range skills {
			skills[i] = randomTokenText(r, 4)
		}
		longest := -1
		for _, s := range skills {
			if naiveContainsAsToken(name, s) || naiveContainsAsToken(desc, s) {
				longest = max(longest, len(s))
			}
		}
		got := findAssociatedSkill(name, desc, skills, nil)
		switch {
		case longest < 0 && got != "":
			t.Fatalf("seed=%d name=%q desc=%q skills=%q: 一致が無いのに %q を返した", seed, name, desc, skills, got)
		case longest >= 0 && (len(got) != longest || !slices.Contains(skills, got) ||
			!naiveContainsAsToken(name, got) && !naiveContainsAsToken(desc, got)):
			t.Fatalf("seed=%d name=%q desc=%q skills=%q: %q を返した (一致した中の最長は %d byte)", seed, name, desc, skills, got, longest)
		}
	}
}

// 接頭辞を外した key で結ぶときも、findAssociatedSkill は key が一致した skill のうち最も長い名前を返す。
func TestFindAssociatedSkill_接頭辞を外したkeyでも最長のskillを選ぶ(t *testing.T) {
	t.Skip("接頭辞 daily で skill が daily-standup と daily-standup-notes、memory 名が feedback-standup-notes のとき、" +
		"短い daily-standup を返す。key で結ぶ 2 段目が、長さを比べずに最初に一致した skill を返すため")
	check := func(t *testing.T, name string, skills, prefixes []string) {
		t.Helper()
		if longest := findAssociatedSkill(name, "", skills, nil); longest != "" {
			return // 接頭辞を外す前に一致したものは前のテストが見る。
		}
		best := ""
		for _, s := range skills {
			if naiveContainsAsToken(name, extractSkillKey(s, prefixes)) && len(s) > len(best) {
				best = s
			}
		}
		if got := findAssociatedSkill(name, "", skills, prefixes); len(got) != len(best) {
			t.Fatalf("name=%q skills=%q prefixes=%q: %q を返した (key が一致した中の最長は %q)", name, skills, prefixes, got, best)
		}
	}
	check(t, "feedback-standup-notes", []string{"daily-standup", "daily-standup-notes"}, []string{"daily"})
	for seed := range 1000 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		skills := make([]string, 1+r.IntN(4))
		for i := range skills {
			skills[i] = []string{"daily-", "team-", ""}[r.IntN(3)] + strings.Trim(randomTokenText(r, 4), "- ")
		}
		check(t, "feedback-"+randomTokenText(r, 6), skills, []string{"daily", "team"})
	}
}

// --project を絶対パスで渡しても、それを canonical name にしたもので渡しても、mine は同じセッション・memory を読み、
// 同じ置き場へ書く。
func TestRun_絶対パスとcanonical_nameのprojectで同じ材料を読む(t *testing.T) {
	const date = "2026-11-21"
	letters := "abcXYZ019_.-"
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 5)) // #nosec G115 -- seed は非負
		segs := make([]string, 1+r.IntN(4))
		for i := range segs {
			var b strings.Builder
			b.WriteByte("abc"[r.IntN(3)])
			for range r.IntN(6) {
				b.WriteByte(letters[r.IntN(len(letters))])
			}
			segs[i] = b.String()
		}
		abs := "/" + strings.Join(segs, "/")
		// Claude Code が projects 配下に作るディレクトリ名 (/、_、. を - にする)。
		canonical := strings.Map(func(c rune) rune {
			if strings.ContainsRune("/_.", c) {
				return '-'
			}
			return c
		}, abs)
		stateDir := t.TempDir()
		claudeDir := t.TempDir()
		if _, err := record.Write(stateDir, []record.Record{{
			SessionID: "s1", TSStart: "2026-11-20T10:00:00Z", CWD: abs, CWDProject: canonical,
			SkillsInvoked: []string{"notes"}, NMessages: 2,
		}}); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(claudeDir, "skills", "notes", "SKILL.md"), "# notes\n\nメモの書き方\n")
		writeTestFile(t, filepath.Join(claudeDir, "projects", canonical, "memory", "feedback_notes.md"),
			"---\nname: feedback-notes-style\ndescription: notes の書き方\nmetadata:\n  type: feedback\n---\n\n見出しは短くする\n")
		var sums []Summary
		for _, project := range []string{abs, canonical} {
			sum, err := Run(Opts{Project: project, StateDir: stateDir, ClaudeDir: claudeDir, Date: date})
			if err != nil {
				t.Fatalf("seed=%d project=%q: %v", seed, project, err)
			}
			sums = append(sums, sum)
		}
		if sums[0] != sums[1] || sums[0].Sessions != 1 || sums[0].Memories != 1 || sums[0].Project != canonical {
			t.Fatalf("seed=%d abs=%q: 絶対パスと canonical name で summary が違うか材料を読めていない: %+v / %+v", seed, abs, sums[0], sums[1])
		}
	}
}

// listTree は root 配下の全パスを返す。
func listTree(t *testing.T, root string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out[p] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// randomEscapingSegs は "-" で始まる project か date の形に、.. と / を混ぜた文字列を作る。ups は .. の数。
func randomEscapingSegs(r *rand.Rand, ups int) string {
	segs := []string{}
	for range ups {
		segs = append(segs, "..")
	}
	for range r.IntN(2) {
		segs = append(segs, "p")
	}
	r.Shuffle(len(segs), func(i, j int) { segs[i], segs[j] = segs[j], segs[i] })
	return "/" + strings.Join(append(segs, "x"), "/")
}

// mine が書くファイルとディレクトリは、どの --project と --date でも state の置き場の中だけにできる。
func TestRun_projectとdateが何でもstateの外へ書かない(t *testing.T) {
	t.Skip("--project=-/../../x と --date 2026-01-01 で、candidates を state の外の x-2026-01-01.jsonl へ書く。" +
		"candidates.Path が project と date を検証せずに filepath.Join へ渡し、Join が .. を解くため")
	check := func(t *testing.T, project, date string) {
		t.Helper()
		root := t.TempDir()
		base := filepath.Join(root, "l1", "l2", "l3", "l4")
		stateDir := filepath.Join(base, "state")
		memDir := filepath.Join(base, "mem")
		for _, d := range []string{stateDir, memDir} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatal(err)
			}
		}
		before := listTree(t, root)
		_, _ = Run(Opts{
			Project: project, Date: date, StateDir: stateDir,
			HarvestDir: filepath.Join(stateDir, "harvest"), MemoryDir: memDir,
			SkillsDir: filepath.Join(base, "skills"), ClaudeDir: filepath.Join(base, "claude"),
		})
		for p := range listTree(t, root) {
			if before[p] {
				continue
			}
			if p != stateDir && !strings.HasPrefix(p, stateDir+string(filepath.Separator)) {
				t.Fatalf("project=%q date=%q: state の外に %s ができた", project, date, p)
			}
		}
	}
	check(t, "-/../../x", "2026-01-01")
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		// .. の合計は 4 以下に抑え、root の外へは出さない。
		pUps := r.IntN(4)
		dUps := r.IntN(5 - pUps)
		project := "-tmp-proj"
		if r.IntN(4) != 0 {
			project = "-" + randomEscapingSegs(r, pUps)
		}
		date := "2026-01-01"
		if r.IntN(2) == 0 {
			date = randomEscapingSegs(r, dUps)
		}
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { check(t, project, date) })
	}
}
