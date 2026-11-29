package depscli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// hook の stdin の seed。各 event と tool の正しい形と、壊れた形、ファイル名に使えない session ID を混ぜる。
var ingestSeeds = []string{
	"",
	"{",
	"null",
	`{"session_id": "s1"}`,
	taskCreateInput("/w"),
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "PostToolUse", "tool_name": "TaskUpdate", "tool_input": {"taskId": "1", "status": "completed"}, "tool_response": {"success": true}}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "PostToolUse", "tool_name": "TodoWrite", "tool_input": {"todos": [{"content": "a", "status": "pending"}]}}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "PostToolUse", "tool_name": "Bash", "tool_input": {"command": "gh pr create"}, "tool_response": {"stdout": "https://github.com/o/r/pull/1"}}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "SessionStart", "source": "resume"}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "UserPromptSubmit", "prompt": "直して"}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "Stop"}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "SessionEnd", "reason": "exit"}`,
	`{"session_id": "../x", "cwd": "rel", "hook_event_name": "UserPromptSubmit", "prompt": "p"}`,
	`{"session_id": "s1", "cwd": "/w", "hook_event_name": "Nope", "tool_name": "Nope"}`,
}

// ingest-task と ingest-work は、どの stdin でも exit 0 で返り、stdout に何も出さない。hook の stdout は会話の context に
// 入り、exit が 0 でなければセッションの作業に割り込む。
func FuzzIngest_どのstdinでもexit0でstdoutに何も出さない(f *testing.F) {
	root := f.TempDir()
	f.Setenv("HOME", root)
	f.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	f.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	for _, s := range ingestSeeds {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, stdin string, work bool) {
		var cmd *cobra.Command
		if work {
			cmd = newIngestWorkCmd()
		} else {
			cmd = newIngestTaskCmd()
		}
		var out bytes.Buffer
		cmd.SetIn(strings.NewReader(stdin))
		cmd.SetOut(&out)
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("stdin %q (work %v): Execute() error = %v", stdin, work, err)
		}
		if out.Len() != 0 {
			t.Fatalf("stdin %q (work %v): stdout に %q を出した", stdin, work, out.String())
		}
	})
}
