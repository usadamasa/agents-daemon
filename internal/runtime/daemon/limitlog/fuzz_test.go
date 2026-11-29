package limitlog

// 上限の出来事に写す本文の切り詰めが、どんな文字列でも決めた長さに収まり、文字の途中で切らないことを
// go の fuzz で確かめる。`go test` は seed だけを回し、`task fuzz` が乱択で探す。

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// 本文の切り詰めは n rune 以下に収め、n rune を超える本文はちょうど n rune にする。有効な UTF-8 の本文は
// 先頭からの接頭辞に切り、rune の途中で切らない (結果も有効な UTF-8)。
func FuzzHeadRunes(f *testing.F) {
	f.Add("You've hit your session limit · resets 7:50pm (Asia/Tokyo)", TextLimit)
	f.Add(strings.Repeat("上限に達しました。", 40), TextLimit)
	f.Add(strings.Repeat("x", TextLimit)+"⏺", TextLimit)
	f.Add("", 0)
	f.Add("\xff\xfe上限", 1)
	f.Fuzz(func(t *testing.T, s string, n int) {
		n = (n%(2*TextLimit) + 2*TextLimit) % (2 * TextLimit)
		got := headRunes(s, n)
		count := utf8.RuneCountInString(got)
		if count > n {
			t.Fatalf("headRunes(%q, %d) = %q は %d rune", s, n, got, count)
		}
		if utf8.RuneCountInString(s) > n && count != n {
			t.Fatalf("headRunes(%q, %d) = %q は %d rune (長い本文は n rune に切る)", s, n, got, count)
		}
		if !utf8.ValidString(s) {
			return
		}
		if !utf8.ValidString(got) {
			t.Fatalf("headRunes(%q, %d) = %q は有効な UTF-8 でない", s, n, got)
		}
		if !strings.HasPrefix(s, got) {
			t.Fatalf("headRunes(%q, %d) = %q は本文の接頭辞でない", s, n, got)
		}
	})
}
