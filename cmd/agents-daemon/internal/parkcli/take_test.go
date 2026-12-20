package parkcli

import (
	"path/filepath"
	"strings"
	"testing"
)

// park take は、daemon から pane の見えるセッションの 1 つにだけ着手を取らせ、release が返す。取れたことと断ったことは
// 出来事のログに残る。
func TestParkTakeAndRelease(t *testing.T) {
	root := parkTestEnv(t)
	id := add(t, addReq(t, "placer", "/w/r", "脇のバグ")).Item.ID
	writeDaemonStatus(t, root, `{"pane_id": "p1", "session_id": "A"}, {"pane_id": "p2", "session_id": "B"}`)
	run := func(sub, session string) (string, error) {
		out, _, err := runPark(t, sub, req(t, map[string]any{"id": id, "session_id": session}))
		return out, err
	}

	out, err := run("take", "A")
	if err != nil || decodeItem(t, out).TakenBy != "A" {
		t.Fatalf("park take A: %v\n%s", err, out)
	}
	if _, err := run("take", "B"); err == nil || !strings.Contains(err.Error(), "セッション A が着手している") {
		t.Errorf("park take B: err = %v", err)
	}
	if _, err := run("take", "unseen"); err == nil {
		t.Error("pane の見えないセッションが着手した")
	}
	out, err = run("release", "A")
	if err != nil || decodeItem(t, out).TakenBy != "" {
		t.Errorf("park release A: %v\n%s", err, out)
	}

	var got []string
	for _, l := range eventLines(t, filepath.Join(root, "state", "agents-daemon")) {
		if strings.Contains(l, "op=") || strings.HasPrefix(l, "park.take") || strings.HasPrefix(l, "park.release") {
			got = append(got, strings.SplitN(l, " reason=", 2)[0])
		}
	}
	equalLines(t, got, []string{
		"park.take session=A memo=" + id,
		"park.failed op=take session=B memo=" + id,
		"park.failed op=take session=unseen memo=" + id,
		"park.release session=A memo=" + id,
	})
}

// 着手されたメモは、force を付けなければ別のセッションへ渡せない。着手した本人が直し終えたときは付けなくてよい。
func TestParkSet_着手されたメモ(t *testing.T) {
	root := parkTestEnv(t)
	writeDaemonStatus(t, root, `{"pane_id": "p1", "session_id": "A"}`)
	for _, c := range []struct {
		name string
		req  map[string]any
		ok   bool
	}{
		{"別のセッションへ渡す", map[string]any{"to_session": "B"}, false},
		{"force で渡す", map[string]any{"to_session": "B", "force": true}, true},
		{"着手した本人が片付ける", map[string]any{"to_session": "A"}, true},
	} {
		id := add(t, addReq(t, "placer", "/w/r", c.name)).Item.ID
		if _, _, err := runPark(t, "take", req(t, map[string]any{"id": id, "session_id": "A"})); err != nil {
			t.Fatal(err)
		}
		c.req["id"], c.req["status"], c.req["from"] = id, "handed", "open"
		if _, _, err := runPark(t, "set", req(t, c.req)); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok %v", c.name, err, c.ok)
		}
	}
}

// park hand も同じ検査を通る。断ったときは何も送らない。
func TestParkHand_着手されたメモは渡さない(t *testing.T) {
	root := parkTestEnv(t)
	writeDaemonStatus(t, root, `{"pane_id": "p1", "session_id": "A"}`)
	id := add(t, addReq(t, "placer", "/w/r", "t")).Item.ID
	if _, _, err := runPark(t, "take", req(t, map[string]any{"id": id, "session_id": "A"})); err != nil {
		t.Fatal(err)
	}
	_, _, err := runPark(t, "hand", req(t, map[string]any{"id": id, "intent": "task", "to_session": "B", "session_id": "app"}))
	if err == nil || !strings.Contains(err.Error(), "セッション A が着手している") {
		t.Errorf("park hand: err = %v", err)
	}
}
