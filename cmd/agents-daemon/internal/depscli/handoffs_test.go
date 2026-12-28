package depscli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/protocol"
)

func runHandoffs(t *testing.T, stdin string) (protocol.HandoffList, error) {
	t.Helper()
	cmd := newHandoffsCmd()
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		return nil, err
	}
	var got protocol.HandoffList
	if err := protocol.Decode(bytes.NewReader(out.Bytes()), "HandoffList", &got); err != nil {
		t.Fatalf("出力 %s が schema の形でない: %v", out.String(), err)
	}
	return got, nil
}

// session_id を省くと、呼んだセッション自身 (Bash の環境の session ID) の渡した先を返す。stdin の session_id があれば
// そちらを使う。
func TestHandoffs_呼んだセッションの渡した先(t *testing.T) {
	root := testEnv(t)
	state := filepath.Join(root, "state", "agents-daemon")
	writeFile(t, filepath.Join(state, "lineage", "a.json"), `{"parent": "self", "child": "mine", "via": "spawn", "created_at": "2026-12-28T09:00:00Z"}`)
	writeFile(t, filepath.Join(state, "lineage", "b.json"), `{"parent": "other", "child": "theirs", "via": "spawn", "created_at": "2026-12-28T09:00:00Z"}`)

	t.Setenv("CLAUDE_CODE_SESSION_ID", "self")
	for stdin, want := range map[string]string{`{}`: "mine", `{"session_id": "other"}`: "theirs"} {
		got, err := runHandoffs(t, stdin)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].SessionID != want {
			t.Errorf("handoffs %s = %+v, want %s の 1 件", stdin, got, want)
		}
	}
}

// 環境にも stdin にも session ID が無ければ、誰の渡した先かが決まらないので error にする。
func TestHandoffs_セッションの外から(t *testing.T) {
	testEnv(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if _, err := runHandoffs(t, `{}`); err == nil || !strings.Contains(err.Error(), "CLAUDE_CODE_SESSION_ID") {
		t.Errorf("err = %v, want CLAUDE_CODE_SESSION_ID を挙げる error", err)
	}
}
