package tablabel

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// 付ける名前として受け付けた名前は、1 行で 64 文字以下、前後に空白が無く、制御文字を含まない。受け付けない名前では
// rex に session も window も引かせず、名前も付けさせない。名前は任意のバイト列 (不正な UTF-8 を含む) で与える。
func FuzzRun_受け付けた名前は1行で64文字以下で制御文字を含まない(f *testing.F) {
	for _, s := range []string{
		"タブ名の追従", "fix-login-redirect", " 前に空白", "後ろに空白 ", "改行\nを含む", "CR\rを含む", "タブ\tを含む",
		"制御\x07文字", "DEL\x7f", "C1\u0085制御", "NBSP" + string(rune(0xa0)), string(rune(0x3000)) + "全角空白", strings.Repeat("あ", 64),
		strings.Repeat("あ", 65), "\xff\xfe", "a\xe3\x81",
		string(rune(0x2028)) + "行区切り", "a" + string(rune(0x2028)) + "b", string(rune(0x200b)) + "ゼロ幅",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, label string) {
		if label == "" {
			return // 空は読むだけの依頼
		}
		h := &fakeHost{window: window, label: "old-name"}
		_, err := run(t, h, Request{Place: here, Label: label})
		if err != nil {
			if len(h.sessions) != 0 || len(h.sets) != 0 {
				t.Fatalf("名前 %q を受け付けなかったのに rex を呼んだ: sessions=%v sets=%v", label, h.sessions, h.sets)
			}
			return
		}
		if strings.ContainsAny(label, "\n\r") {
			t.Fatalf("名前 %q は 1 行でない", label)
		}
		if n := utf8.RuneCountInString(label); n > 64 {
			t.Fatalf("名前 %q は %d 文字で 64 文字を超える", label, n)
		}
		first, _ := utf8.DecodeRuneInString(label)
		last, _ := utf8.DecodeLastRuneInString(label)
		if unicode.IsSpace(first) || unicode.IsSpace(last) {
			t.Fatalf("名前 %q は前後に空白を持つ", label)
		}
		for _, c := range label {
			if unicode.IsControl(c) {
				t.Fatalf("名前 %q は制御文字 %U を含む", label, c)
			}
		}
	})
}
