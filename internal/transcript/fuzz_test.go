package transcript

import (
	"encoding/json"
	"testing"
)

// Parse は任意の行で panic しない。会話の entry と読んだ行は、type が user か assistant で、isMeta でも isSidechain でもない。
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		``,
		`{}`,
		`{"type":"user","uuid":"u1","message":{"content":"hi"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"error":"rate_limit","quotaLimits":{"resetsAt":1760000000}}`,
		`{"type":"user","isMeta":true}`,
		`{"type":"assistant","isSidechain":true}`,
		`{"type":"system"}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"a"},{"type":"tool_use"}]}}`,
		`{"type":"user","timestamp":"not-a-time"}`,
		`{"type":"assistant","quotaLimits":{"resetsAt":-9223372036854775808}}`,
		`{"type":"user"`,
		`[1,2]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		e, ok := Parse(line)
		if !ok {
			return
		}
		if e.Type != "user" && e.Type != "assistant" {
			t.Fatalf("Parse(%q) が type %q の行を会話の entry にした", line, e.Type)
		}
		var flags struct {
			Type        string `json:"type"`
			IsMeta      bool   `json:"isMeta"`
			IsSidechain bool   `json:"isSidechain"`
		}
		if err := json.Unmarshal(line, &flags); err != nil {
			t.Fatalf("Parse(%q) が JSON として読めない行を会話の entry にした: %v", line, err)
		}
		if flags.IsMeta || flags.IsSidechain {
			t.Fatalf("Parse(%q) が isMeta=%v isSidechain=%v の行を会話の entry にした", line, flags.IsMeta, flags.IsSidechain)
		}
		if flags.Type != e.Type {
			t.Fatalf("Parse(%q) の Type %q が行の type %q と違う", line, e.Type, flags.Type)
		}
	})
}

// ProjectDirName はバイト長を保ち、出力は英数字と `-` だけで、英数字のバイトは同じ位置に残る。2 回当てても変わらない。
func FuzzProjectDirName(f *testing.F) {
	for _, s := range []string{"", "/Users/x/src/github.com/a", "C:\\work\\プロジェクト", "a-b_c.d e", "\x00\xff", "/tmp/0123456789/AZaz"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cwd string) {
		got := ProjectDirName(cwd)
		if len(got) != len(cwd) {
			t.Fatalf("ProjectDirName(%q) = %q: バイト長が %d から %d に変わった", cwd, got, len(cwd), len(got))
		}
		for i := range len(got) {
			c, in := got[i], cwd[i]
			isAlnum := func(b byte) bool { return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' }
			switch {
			case isAlnum(in) && c != in:
				t.Fatalf("ProjectDirName(%q) = %q: 位置 %d の英数字 %q が %q になった", cwd, got, i, in, c)
			case !isAlnum(in) && c != '-':
				t.Fatalf("ProjectDirName(%q) = %q: 位置 %d の英数字でない %q が `-` でなく %q になった", cwd, got, i, in, c)
			}
		}
		if again := ProjectDirName(got); again != got {
			t.Fatalf("ProjectDirName は冪等でない: %q → %q → %q", cwd, got, again)
		}
	})
}
