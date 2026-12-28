package parkcli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/spawn"
)

const (
	callerSession  = "0f2e9c4d-5a6b-4c7d-8e9f-a0b1c2d3e4f5"
	spawnedSession = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
)

var lineageAt = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func lineageRecords(t *testing.T, stateDir string) []lineage.Record {
	t.Helper()
	recs, err := lineage.New(stateDir).List()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// spawn は、起こした側のセッション (Bash の環境の session ID) と起こしたセッションの組を書く。会話を写して起こした
// ときの経路は fork。claude が前景になるのを待ち切れたときも、セッションはできているので書く。
func TestRecordSpawn(t *testing.T) {
	for name, tc := range map[string]struct {
		req  spawn.Request
		res  spawn.Result
		want lineage.Record
	}{
		"新しいセッション": {
			req:  spawn.Request{Repo: "/r/a"},
			res:  spawn.Result{SessionID: spawnedSession, Foreground: true},
			want: lineage.Record{Parent: callerSession, Child: spawnedSession, Via: lineage.ViaSpawn, CreatedAt: lineageAt},
		},
		"会話を写したセッション": {
			req:  spawn.Request{Repo: "/r/a", ForkFrom: callerSession},
			res:  spawn.Result{SessionID: spawnedSession, Foreground: true},
			want: lineage.Record{Parent: callerSession, Child: spawnedSession, Via: lineage.ViaFork, CreatedAt: lineageAt},
		},
		"前景になるのを待ち切れた": {
			req:  spawn.Request{Repo: "/r/a"},
			res:  spawn.Result{SessionID: spawnedSession, Detail: "待ち切れた"},
			want: lineage.Record{Parent: callerSession, Child: spawnedSession, Via: lineage.ViaSpawn, CreatedAt: lineageAt},
		},
	} {
		t.Run(name, func(t *testing.T) {
			stateDir := t.TempDir()
			recordSpawn(stateDir, callerSession, tc.req, tc.res, lineageAt)
			if got := lineageRecords(t, stateDir); !slices.Equal(got, []lineage.Record{tc.want}) {
				t.Errorf("組 = %+v, want [%+v]", got, tc.want)
			}
			if lines := eventLines(t, stateDir); len(lines) != 0 {
				t.Errorf("書けたのに出来事のログがある: %q", lines)
			}
		})
	}
}

// 依存図のアプリから起こしたときは起こした側のセッションが無く、親の無い組を書く。
func TestRecordSpawn_セッションの外から(t *testing.T) {
	stateDir := t.TempDir()
	recordSpawn(stateDir, "", spawn.Request{Repo: "/r/a"}, spawn.Result{SessionID: spawnedSession, Foreground: true}, lineageAt)
	want := []lineage.Record{{Child: spawnedSession, Via: lineage.ViaSpawn, CreatedAt: lineageAt}}
	if got := lineageRecords(t, stateDir); !slices.Equal(got, want) {
		t.Errorf("組 = %+v, want %+v", got, want)
	}
}

// 組を書けなくても spawn は止めず、理由を出来事のログに残す (セッションはもう起きている)。
func TestRecordSpawn_書けない(t *testing.T) {
	stateDir := t.TempDir()
	recordSpawn(stateDir, "not/an/id", spawn.Request{Repo: "/r/a"}, spawn.Result{SessionID: spawnedSession, Foreground: true}, lineageAt)
	if got := lineageRecords(t, stateDir); len(got) != 0 {
		t.Errorf("組 = %+v, want 空", got)
	}
	lines := eventLines(t, stateDir)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "lineage.failed op=spawn child="+spawnedSession+" reason=") {
		t.Errorf("出来事のログ = %q, want lineage.failed op=spawn の 1 行", lines)
	}
}

// park hand は、メモが handed になり宛先のセッションが分かるときに、渡した側と宛先の組をメモの id と一緒に書く。
// 新しく起こした先も、生きていた先も、文面が入力欄に残って止まった先も書く。open に戻したときと、取れなかったときは
// 書かない。
func TestRecordHand(t *testing.T) {
	req := protocol.ParkHandRequest{ID: "m1", Intent: "task", SessionID: "agent-tasks"}
	handed := lineage.Record{Parent: callerSession, Child: spawnedSession, Via: lineage.ViaHand, Memo: "m1", CreatedAt: lineageAt}
	for name, tc := range map[string]struct {
		res  protocol.ParkHandResult
		want []lineage.Record
	}{
		"届いた":       {res: protocol.ParkHandResult{Delivered: true, Status: parking.StatusHanded, To: spawnedSession}, want: []lineage.Record{handed}},
		"届いたか分からない": {res: protocol.ParkHandResult{Status: parking.StatusHanded, To: spawnedSession, Reason: "待ち切れた"}, want: []lineage.Record{handed}},
		"open に戻した": {res: protocol.ParkHandResult{Status: parking.StatusOpen, To: spawnedSession, Reason: "届かない"}},
		"取れなかった":    {res: protocol.ParkHandResult{}},
	} {
		t.Run(name, func(t *testing.T) {
			stateDir := t.TempDir()
			recordHand(stateDir, callerSession, req, tc.res, lineageAt)
			if got := lineageRecords(t, stateDir); !slices.Equal(got, tc.want) {
				t.Errorf("組 = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// 自分へ渡したメモは組にせず、書けなかった出来事としても残さない (models/lineage の NoSelfLineage)。
func TestRecordHand_自分へ渡した(t *testing.T) {
	stateDir := t.TempDir()
	req := protocol.ParkHandRequest{ID: "m1", Intent: "task", SessionID: "agent-tasks"}
	recordHand(stateDir, callerSession, req, protocol.ParkHandResult{Delivered: true, Status: parking.StatusHanded, To: callerSession}, lineageAt)
	if got := lineageRecords(t, stateDir); len(got) != 0 {
		t.Errorf("組 = %+v, want 無し", got)
	}
	if lines := eventLines(t, stateDir); len(lines) != 0 {
		t.Errorf("出来事のログ = %q, want 無し", lines)
	}
}

// 系譜を書く操作は、依存の辺を書かない (models/lineage の LineageAddsNoWait)。
func TestRecordLineage_待ちの辺を増やさない(t *testing.T) {
	stateDir := t.TempDir()
	recordSpawn(stateDir, callerSession, spawn.Request{}, spawn.Result{SessionID: spawnedSession, Foreground: true}, lineageAt)
	req := protocol.ParkHandRequest{ID: "m1", Intent: "task", SessionID: "agent-tasks"}
	recordHand(stateDir, spawnedSession, req, protocol.ParkHandResult{Delivered: true, Status: parking.StatusHanded, To: callerSession}, lineageAt)
	if got := lineageRecords(t, stateDir); len(got) != 2 {
		t.Fatalf("組 = %+v, want 2 つ", got)
	}
	if _, err := os.Stat(edge.New(stateDir).Dir); !os.IsNotExist(err) {
		t.Errorf("辺の置き場: err = %v, want 無い", err)
	}
}

// 起こした側のセッションは Bash の環境の session ID から引く。前後の空白は落とし、無ければ空。
func TestOperatingSession(t *testing.T) {
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": " " + callerSession + "\n"}
	if got := operatingSession(func(k string) string { return env[k] }); got != callerSession {
		t.Errorf("operatingSession() = %q, want %q", got, callerSession)
	}
	if got := operatingSession(func(string) string { return "" }); got != "" {
		t.Errorf("環境に無いとき = %q, want 空", got)
	}
}

// spawn のコマンドは、rex に繋がらず起こせなかったときに組を書かない。
func TestSpawnCmd_起こせなければ組を書かない(t *testing.T) {
	root := parkTestEnv(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", callerSession)
	cmd := newSpawnCmd()
	cmd.SetIn(strings.NewReader(`{"repo": "` + root + `", "prompt": "本文", "model": "sonnet"}`))
	cmd.SetOut(new(strings.Builder))
	cmd.SetErr(new(strings.Builder))
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err == nil {
		t.Fatal("rex が無いのに spawn が通った")
	}
	if got := lineageRecords(t, filepath.Join(root, "state", "agents-daemon")); len(got) != 0 {
		t.Errorf("組 = %+v, want 空", got)
	}
}
