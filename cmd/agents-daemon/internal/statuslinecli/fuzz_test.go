package statuslinecli

// statusline と ingest-statusline が、どんな stdin でも panic せず exit 0 で終わることを go の fuzz で確かめる。

import (
	"strings"
	"testing"
)

// statusline は、壊れた JSON、空、巨大な数を含む任意の stdin と任意の COLUMNS、月額上限でも、panic せずに
// Execute が nil を返す (exit 0)。ingest-statusline も同じで、stdout に何も出さない。
func FuzzStatuslineCmds_どんなstdinでもexit0で終わる(f *testing.F) {
	for _, seed := range []struct{ stdin, columns, spendCap string }{
		{statuslineInput, "120", ""},
		{statuslineInput, "80", "100"},
		{"", "", ""},
		{"{", "50", "x"},
		{"null", "0", "-1"},
		{`[1,2,3]`, "abc", "10"},
		{`{"session_id":"..","cost":{"total_cost_usd":1e308}}`, "200", "50"},
		{`{"session_id":"a/b","context_window":{"used_percentage":-1e30,"total_input_tokens":1e30}}`, "120", ""},
		{`{"rate_limits":{"five_hour":{"used_percentage":1e30,"resets_at":-1e308}}}`, "120", "1"},
		{`{"workspace":{"current_dir":"/nonexistent\n","project_dir":"/"},"model":{"display_name":"a\x00b"}}`, "120", ""},
		{`{"session_id":"s","cost":{"total_cost_usd":"x"}}`, "120", "5"},
		{"{\"session_id\":\"s\"}" + strings.Repeat(" ", 1<<16), "120", ""},
	} {
		f.Add(seed.stdin, seed.columns, seed.spendCap)
	}
	f.Fuzz(func(t *testing.T, stdin, columns, spendCap string) {
		if strings.ContainsRune(columns+spendCap, 0) {
			return // 環境変数の値は NUL を含められない
		}
		// runStatuslineCmd と runIngest は Execute が error を返すとその場で落ちるか、error を返す。
		_, _, _ = runStatuslineCmd(t, stdin, columns, spendCap)
		out, _, _, err := runIngest(t, stdin)
		if err != nil {
			t.Fatalf("ingest-statusline の Execute = %v, want nil (stdin %q)", err, stdin)
		}
		if out != "" {
			t.Fatalf("ingest-statusline が stdout に %q を出した (stdin %q)", out, stdin)
		}
	})
}
