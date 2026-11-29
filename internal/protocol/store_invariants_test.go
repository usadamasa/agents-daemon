package protocol_test

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

// activeTasks は進行中のタスクを session ごとに 1 つ返すだけのタスクの記録。
type activeTasks map[string]string

func (a activeTasks) ActiveTaskID(sessionID string) string { return a[sessionID] }
func (activeTasks) Get(string, string) (record.Task, bool) { return record.Task{}, false }
func (activeTasks) Remove(string, string) error            { return nil }
func (activeTasks) RemoveIfUnchanged(string, string, record.Task, func() error) (bool, error) {
	return true, nil
}

// decodeDir は dir の *.json を 1 つずつ def として Decode する。
func decodeDir(t *testing.T, dir, def string, v any) int {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		f, err := os.Open(path) // #nosec G304 -- t.TempDir の下
		if err != nil {
			t.Fatal(err)
		}
		err = protocol.Decode(f, def, v)
		_ = f.Close()
		if err != nil {
			data, _ := os.ReadFile(path) // #nosec G304 -- t.TempDir の下
			t.Fatalf("%s が書いた %s が schema を通らない: %v", def, data, err)
		}
	}
	return len(paths)
}

// parking と edge の store が state に書いた ParkingItem と Edge のファイルは、どの手順の後でも schema の同じ名前の
// def を満たす (必須の配列を null で書かない、enum の外の語を書かない)。メモの置き直し、status の書き換え、辺の
// 書き直しと導いた辺を乱択で混ぜる。
func TestStore_書いた記録はスキーマを満たす(t *testing.T) {
	kinds := []string{parking.KindAside, parking.KindScope, parking.KindPreference}
	statuses := []string{parking.StatusOpen, parking.StatusHanded, parking.StatusDiscarded}
	refs := []string{"sid:s1", "sid:s2", "session:n", "pr:o/r#1", "issue:o/r#2", "task:s1/1"}
	for seed := range uint64(4) {
		r := rand.New(rand.NewPCG(seed, 96))
		dir := t.TempDir()
		memos, edges := parking.New(dir), edge.New(dir)
		tasks := activeTasks{"s1": "1"}
		var ids []string
		now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.FixedZone("JST", 9*3600))
		for range 20 {
			now = now.Add(time.Duration(r.IntN(3600)) * time.Second)
			switch r.IntN(4) {
			case 0:
				var files []string
				switch r.IntN(3) {
				case 1:
					files = []string{}
				case 2:
					files = []string{"a.go", "b/c.md"}
				}
				req := parking.Request{
					Entry:     parking.Entry{Kind: kinds[r.IntN(3)], Title: []string{"題", " 題 ", "別"}[r.IntN(3)], Detail: []string{"", "d", "e"}[r.IntN(3)], Files: files},
					SessionID: []string{"s1", "s2"}[r.IntN(2)],
				}
				added, err := memos.Park(req, dir, tasks, now)
				if err != nil {
					t.Fatalf("seed %d: Park: %v", seed, err)
				}
				ids = append(ids, added.Item.ID)
			case 1:
				if len(ids) == 0 {
					continue
				}
				status := statuses[r.IntN(3)]
				to := ""
				if status == parking.StatusHanded {
					to = []string{parking.ToSession("s2"), parking.ToRepo("/r")}[r.IntN(2)]
				}
				// from が合わない書き換えは error で何も書かない。
				_, _, _ = memos.Set(ids[r.IntN(len(ids))], status, statuses[r.IntN(3)], to)
			case 2:
				// 自分自身への辺のように書けない組は error で何も書かない。
				_, _ = edges.Add(edge.Endpoint{Ref: refs[r.IntN(len(refs))], CWD: "/w"}, edge.Endpoint{Ref: refs[r.IntN(len(refs))], CWD: "/w"}, []string{"", "n"}[r.IntN(2)], now)
			case 3:
				_, _, _ = edges.AnchorAlone("s1", "/w", "/w", "pr:o/r#1", now)
			}
		}
		var item protocol.ParkingItem
		var e protocol.Edge
		if n := decodeDir(t, memos.Dir, "ParkingItem", &item) + decodeDir(t, edges.Dir, "Edge", &e); n == 0 {
			t.Fatalf("seed %d: 記録を 1 つも書いていない", seed)
		}
	}
}
