package worktree

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

const reasonSeeds = 5000

// gitQuote は git の C 形式の引用 (quote_c_style) を写した自明な引用器。`"`・`\`・制御文字・DEL・0x80 以上の byte を
// 含むときだけ全体を `"` で囲み、`\"`・`\\`・`\a`・`\b`・`\t`・`\n`・`\v`・`\f`・`\r` と、ほかは 3 桁の 8 進 `\NNN` で書く。
// 含まなければそのまま出す。
func gitQuote(s string) string {
	needs := func(c byte) bool { return c == '"' || c == '\\' || c < 0x20 || c == 0x7f || c >= 0x80 }
	quoted := false
	for i := range len(s) {
		quoted = quoted || needs(s[i])
	}
	if !quoted {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case strings.IndexByte("\a\b\t\n\v\f\r", c) >= 0:
			b.WriteByte('\\')
			b.WriteByte("abtnvfr"[strings.IndexByte("\a\b\t\n\v\f\r", c)])
		case needs(c):
			fmt.Fprintf(&b, `\%03o`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// randomReason は引用の要る byte (`"`、`\`、制御文字、DEL、非 ASCII) と、8 進の escape の直後に来うる数字に寄せた理由を引く。
func randomReason(r *rand.Rand) string {
	pieces := []string{
		"claude session x (pid 1)", "a", "Z", " ", "0", "7", "9", `"`, `\`, "\n", "\t", "\r", "\a", "\b", "\v", "\f", "\x00", "\x01", "\x1b",
		"\x7f", "\x80", "\xff", "作業中", "保護", "é", "\\n", `\344`, `""`,
	}
	var b strings.Builder
	for range r.IntN(12) {
		b.WriteString(pieces[r.IntN(len(pieces))])
	}
	return b.String()
}

// lock の理由は、git が porcelain に出す形 (要るときだけ C 形式で引用した形) から unquoteReason で解くと元の文字列に戻る。
// 引用の要らない理由はそのまま返る (#335)。
func TestUnquoteReason_gitの引用を解くと元の理由に戻る(t *testing.T) {
	for seed := range reasonSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		reason := randomReason(r)
		quoted := gitQuote(reason)
		if got := unquoteReason(quoted); got != reason {
			t.Fatalf("seed %d reason=%q quoted=%s: unquoteReason = %q", seed, reason, quoted, got)
		}
	}
}
