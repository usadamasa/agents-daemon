package depscli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// 別の worktree のセッションが、その worktree の branch を添えて載る。呼んだ側の cwd は repo の下のディレクトリでもよい。
func TestPeers(t *testing.T) {
	root := testEnv(t)
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	repo, wt := testRepo(t, filepath.Join(resolved, "src", "a"))
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "state", "agents-daemon")
	pid := strconv.Itoa(os.Getpid())
	writeFile(t, filepath.Join(state, "daemon.pid"), pid+"\n")
	writeFile(t, filepath.Join(state, "status.json"), `{"pid": `+pid+`, "panes": [{"pane_id": "p1", "session_id": "peer", "cwd": "`+wt+`", "agent_status": "working"}]}`)
	writeFile(t, filepath.Join(state, "sessions", "peer.json"), `{"session_id": "peer", "name": "fix-ci", "cwd": "`+wt+`", "repo": "`+repo+`"}`)

	cmd := newPeersCmd()
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(`{"session_id": "self", "cwd": "` + sub + `"}`))
	cmd.SetOut(&out)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got protocol.RepoPeerList
	if err := protocol.Decode(bytes.NewReader(out.Bytes()), "RepoPeerList", &got); err != nil {
		t.Fatalf("出力 %s が schema の形でない: %v", out.String(), err)
	}
	want := protocol.RepoPeer{SessionID: "peer", SessionName: "fix-ci", Title: "wt", State: "working", CWD: wt, Branch: "wt"}
	if len(got) != 1 || got[0] != want {
		data, _ := json.Marshal(want)
		t.Errorf("peers = %s, want [%s]", out.String(), data)
	}
}
