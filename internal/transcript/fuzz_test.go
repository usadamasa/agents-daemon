package transcript

import (
	"encoding/json"
	"testing"
)

// conversationEntry は任意の行で panic しない。会話の entry と読んだ行は、type が user か assistant で、isMeta でも isSidechain でもない。
func FuzzConversationEntry(f *testing.F) {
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
		e, ok := conversationEntry(line)
		if !ok {
			return
		}
		if e.Type != "user" && e.Type != "assistant" {
			t.Fatalf("conversationEntry(%q) が type %q の行を会話の entry にした", line, e.Type)
		}
		var flags struct {
			Type        string `json:"type"`
			IsMeta      bool   `json:"isMeta"`
			IsSidechain bool   `json:"isSidechain"`
		}
		if err := json.Unmarshal(line, &flags); err != nil {
			t.Fatalf("conversationEntry(%q) が JSON として読めない行を会話の entry にした: %v", line, err)
		}
		if flags.IsMeta || flags.IsSidechain {
			t.Fatalf("conversationEntry(%q) が isMeta=%v isSidechain=%v の行を会話の entry にした", line, flags.IsMeta, flags.IsSidechain)
		}
		if flags.Type != e.Type {
			t.Fatalf("conversationEntry(%q) の Type %q が行の type %q と違う", line, e.Type, flags.Type)
		}
	})
}
