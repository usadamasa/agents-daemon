package mention

import (
	"strconv"
	"strings"
	"testing"
)

// writtenAsMention は text に「#N」が、N の前に 0 を付けず、直後に ASCII の語の文字を続けずに書かれているか。
func writtenAsMention(text string, number int) bool {
	needle := "#" + strconv.Itoa(number)
	for from := 0; ; {
		at := strings.Index(text[from:], needle)
		if at < 0 {
			return false
		}
		end := from + at + len(needle)
		if end == len(text) || !strings.ContainsRune("_0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", rune(text[end])) {
			return true
		}
		from += at + 1
	}
}

// checkMentions は拾った言及の列が、鍵ごとに 1 つで、repo が空でなく、番号が 1 以上で text に書かれた形であるかを見る。
func checkMentions(t *testing.T, what, text string, ms []Mention) {
	t.Helper()
	seen := map[string]bool{}
	for _, m := range ms {
		if seen[m.Key()] {
			t.Fatalf("%s(%q): 鍵 %q の言及が 2 つ以上ある: %v", what, text, m.Key(), ms)
		}
		seen[m.Key()] = true
		if m.Repo == "" {
			t.Fatalf("%s(%q): repo の空の言及 %v がある", what, text, m)
		}
		if m.Number < 1 {
			t.Fatalf("%s(%q): 番号 %d が 1 未満", what, text, m.Number)
		}
		if !writtenAsMention(text, m.Number) {
			t.Fatalf("%s(%q): 番号 %d が先頭に 0 の無い #N の形で書かれていない", what, text, m.Number)
		}
	}
}

// 任意の題と note から拾った言及は、鍵 (小文字の owner/repo#N) ごとに 1 つで、repo は空でなく、番号は 1 以上で、
// 文面に先頭の 0 無しで書かれている。どの文面でも panic しない。
func FuzzResolve_言及は鍵ごとに1つで番号は1以上(f *testing.F) {
	for _, s := range []string{
		"o/r#12 を見る", "pr:o/r#3 と issue:o/r#4", "#469 の PR", "agents-daemon#469", "PR#392 の報告待ち",
		"agents-daemon #366", "Agents-Daemon #5", "o/r#5 と #5 と #6", "PR A (#661+#662) → #663", "題は#12で",
		"# 題 #0 #12abc a#b", "#1/#2 &#3", "#7 と #7 と usadamasa/agents-daemon#7", "#007 #99999999999999999999",
		"USADAMASA/AGENTS-DAEMON#7 usadamasa/agents-daemon#7", "a/b/c#1 -/-#2 .#3 :#4", "##5 #\x00#6",
	} {
		f.Add(s, "usadamasa/workspace")
	}
	f.Fuzz(func(t *testing.T, text, fallback string) {
		checkMentions(t, "inText", text, inText(text, fallback, known))
		ends := [2]end{{Ref: "pr:o/r#9", Repo: fallback}, {Ref: "sid:s1", Repo: daemonRepo}}
		checkMentions(t, "inNote", text, inNote(text, ends, known))
	})
}
