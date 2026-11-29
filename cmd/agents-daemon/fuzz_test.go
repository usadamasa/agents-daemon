package main

// SessionStart と UserPromptSubmit の hook が stdin をそのまま渡すサブコマンドが、どんな stdin でも stdout に何も出さず
// exit 0 で終わることを go の fuzz で確かめる。hook の stdout は会話の context に入る。

import (
	"bytes"
	"strings"
	"testing"
)

// hookCommands は hook (ingest-*.sh) がバイナリに渡す引数。ingest-work と ingest-task は depscli の fuzz が確かめる。
// dream harvest --detach は子を detach して起こすので含めない (dream-harvest.sh は stdout を stderr へ寄せて exec する)。
var hookCommands = [][]string{
	{"ingest-turn-failure"},
	{"ingest-quota-resume"},
}

// hook が呼ぶサブコマンドは、壊れた JSON、空、巨大な入力を含む任意の stdin で、stdout に何も出さず Execute が nil を返す。
func FuzzHookCommands_どんなstdinでもstdoutは空でexit0(f *testing.F) {
	for i := range hookCommands {
		for _, stdin := range []string{
			"",
			"not json",
			"{",
			"null",
			`[1,2]`,
			`{"hook_event_name":"SessionStart","session_id":"s1","cwd":"/nonexistent","source":"startup"}`,
			`{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"題"}`,
			`{"hook_event_name":"PostToolUse","session_id":"..","tool_name":"TaskCreate","tool_input":{"subject":"x"},"tool_response":{"task":{"id":"1"}}}`,
			`{"hook_event_name":"StopFailure","session_id":"a/b","error":"rate_limit"}`,
			`{"hook_event_name":"Notification","session_id":"s","message":"` + strings.Repeat("x", 1<<16) + `"}`,
		} {
			f.Add(uint8(i), stdin) // #nosec G115 -- i は hookCommands の添字
		}
	}
	f.Fuzz(func(t *testing.T, which uint8, stdin string) {
		root := t.TempDir()
		t.Setenv("HOME", root)
		t.Setenv("XDG_STATE_HOME", root+"/state")
		t.Setenv("XDG_CONFIG_HOME", root+"/config")
		t.Setenv("XDG_CACHE_HOME", root+"/cache")
		t.Setenv("CLAUDE_CONFIG_DIR", root+"/claude")
		args := hookCommands[int(which)%len(hookCommands)]
		cmd := newRootCmd()
		var stdout, stderr bytes.Buffer
		cmd.SetIn(strings.NewReader(stdin))
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v (stdin %q): Execute = %v, want nil", args, stdin, err)
		}
		if stdout.Len() != 0 {
			t.Fatalf("%v (stdin %q): stdout に %q を出した", args, stdin, stdout.String())
		}
	})
}
