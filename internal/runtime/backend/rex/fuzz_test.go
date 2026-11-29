package rex

import (
	"strings"
	"testing"
)

// lineCount は末尾の改行を行に数えない行数。
func lineCount(s string) int {
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

// tailLines は任意の画面と正の n で、元の画面の接尾辞を返す。結果の行数は n 以下で、元が n 行より多ければちょうど n 行。
// 末尾の改行の有無は元と同じ。
func FuzzTailLines(f *testing.F) {
	for _, s := range []string{"", "\n", "a", "a\nb\nc\n", "a\nb\nc", "\n\n\n", "x\r\ny\n", "あ\nい\nう\n"} {
		for _, n := range []int{1, 2, 3, 10} {
			f.Add(s, n)
		}
	}
	f.Fuzz(func(t *testing.T, s string, n int) {
		if n <= 0 || n > 1000 {
			return
		}
		got := tailLines(s, n)
		if !strings.HasSuffix(s, got) {
			t.Fatalf("tailLines(%q, %d) = %q は元の接尾辞でない", s, n, got)
		}
		if strings.HasSuffix(got, "\n") != strings.HasSuffix(s, "\n") {
			t.Fatalf("tailLines(%q, %d) = %q で末尾の改行の有無が変わった", s, n, got)
		}
		want := min(lineCount(s), n)
		if lineCount(got) != want {
			t.Fatalf("tailLines(%q, %d) = %q は %d 行, want %d 行", s, n, got, lineCount(got), want)
		}
	})
}
