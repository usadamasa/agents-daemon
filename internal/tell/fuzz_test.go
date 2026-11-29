package tell

import (
	"strings"
	"testing"
)

// nbsp は空の入力欄に出る NBSP (U+00A0)。
var nbsp = string(rune(0xa0))

// 入力欄の残りを読む 2 つの関数は、任意の画面の文字列 (不正な UTF-8 と途中で切れた ESC シーケンスを含む) で panic せず、
// ❯ を含まない画面では入力欄を見つけない (inputRemainder は found=false で空、typedRemainder は空)。見つけた残りは
// 1 行で、前後に空白を持たない。
func FuzzRemainder_入力欄の無い画面では残りを見つけない(f *testing.F) {
	for _, s := range []string{
		"", "❯ ", "❯" + nbsp, "出力\n❯ 打ちかけ", "  ❯ a\n❯ b", "❯", "\xe2\x9d", "\x1b[", "\x1b[2", "\x1b[2m❯ 提案\x1b[0m",
		"\x1b[38;2;1;2;3m❯\x1b[22m x", "❯ \x1b[2mdim\x1b[m typed", "\xff❯\xfe", "a\x1b]0;title\x07❯ b", "\x1b[\xe2\x9d\xaf",
		"no prompt here\n> x", "\r\n❯ \r",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, screen string) {
		rest, found := inputRemainder(screen)
		typed := typedRemainder(screen)
		if !strings.Contains(screen, promptMark) {
			if found || rest != "" {
				t.Fatalf("inputRemainder(%q) = (%q, %v), want ❯ の無い画面では (\"\", false)", screen, rest, found)
			}
			if typed != "" {
				t.Fatalf("typedRemainder(%q) = %q, want ❯ の無い画面では空", screen, typed)
			}
		}
		for name, got := range map[string]string{"inputRemainder": rest, "typedRemainder": typed} {
			if strings.Contains(got, "\n") {
				t.Fatalf("%s(%q) = %q, want 1 行", name, screen, got)
			}
			if strings.Trim(got, " \t"+nbsp) != got {
				t.Fatalf("%s(%q) = %q, want 前後に空白を持たない", name, screen, got)
			}
		}
	})
}
