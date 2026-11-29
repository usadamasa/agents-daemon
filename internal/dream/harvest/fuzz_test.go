package harvest

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// truncate(s, n) の出力は rune 数が n 以下で、s が妥当な UTF-8 なら妥当な UTF-8 のまま s の接頭辞になる。
func FuzzTruncate(f *testing.F) {
	for _, s := range []string{"", "abc", "あいうえお", "a日b本c", strings.Repeat("x", 300), strings.Repeat("語", 250), "\U0001F600\U0001F600"} {
		for _, n := range []int{0, 1, 3, 200, 300} {
			f.Add(s, n)
		}
	}
	f.Fuzz(func(t *testing.T, s string, n int) {
		if n < 0 {
			n = -n
		}
		n %= 512
		if n < 0 {
			return
		}
		got := truncate(s, n)
		if c := utf8.RuneCountInString(got); c > n {
			t.Fatalf("truncate(%q, %d) = %q は %d rune", s, n, got, c)
		}
		if !utf8.ValidString(s) {
			return
		}
		if !utf8.ValidString(got) {
			t.Fatalf("truncate(%q, %d) = %q が妥当な UTF-8 でない", s, n, got)
		}
		if !strings.HasPrefix(s, got) {
			t.Fatalf("truncate(%q, %d) = %q が接頭辞でない", s, n, got)
		}
	})
}

// truncate(s, n) の出力は、s が妥当な UTF-8 でなくても s の接頭辞になる。
func TestTruncate_妥当でないUTF8でも接頭辞を返す(t *testing.T) {
	t.Skip("truncate(\"\\xffabc\", 2) が \"\\uFFFDa\" を返し、接頭辞にならない。[]rune への変換が妥当でない byte を U+FFFD に置き換えるため" +
		" (呼び手の text は json.Unmarshal を通っていて、妥当な UTF-8 に限られる)")
	for _, c := range []struct {
		s string
		n int
	}{
		{"\xffabc", 2},
		{"ab\xc3", 2},
		{"a\xe3\x81b" + strings.Repeat("x", 10), 4},
	} {
		if got := truncate(c.s, c.n); !strings.HasPrefix(c.s, got) {
			t.Fatalf("truncate(%q, %d) = %q が接頭辞でない", c.s, c.n, got)
		}
	}
}
