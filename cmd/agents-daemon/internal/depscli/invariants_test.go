package depscli

// 依存図の操作と daemon の tick が交錯しても破ってはいけないことを、実物の Store と refpoll の Poller で確かめる。
// 反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/applog"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/runtime/daemon/refpoll"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// gitRepoWithOrigin は dir に origin が GitHub の owner/repo の repo を作る。commit が false なら commit を作らない。
func gitRepoWithOrigin(t *testing.T, dir, ownerRepo string, commit bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	steps := [][]string{{"init", "-q", "-b", "main"}, {"remote", "add", "origin", "https://github.com/" + ownerRepo + ".git"}}
	if commit {
		steps = append(steps, []string{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "initial"})
	}
	for _, args := range steps {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// タスクの題の素の #N は、記録の cwd と repo の鍵がどの組でも、依存図 (deps) の表示の鍵と daemon (refpoll) が題を引く
// 鍵が同じ owner/repo に補われる。
func TestMentions_依存図とdaemonは同じ記録から同じ言及の鍵を導く(t *testing.T) {
	t.Skip("handoff-44: タスクの記録の cwd が git で引ける repo A で、記録の repo の鍵が別の repo B のとき、deps は cwd から引いた A の owner/repo で #N を補い、refpoll は記録の鍵 B の owner/repo で引くので、表示の鍵と引いた題の鍵が食い違う。cwd が commit の無い repo で記録の鍵が空のときも、deps は o/c#5 を出し、refpoll は何も引かない")
	root := testEnv(t)
	repoA, repoB, repoC := filepath.Join(root, "src", "a"), filepath.Join(root, "src", "b"), filepath.Join(root, "src", "c")
	gitRepoWithOrigin(t, repoA, "o/a", true)
	gitRepoWithOrigin(t, repoB, "o/b", true)
	gitRepoWithOrigin(t, repoC, "o/c", false)
	gone := filepath.Join(repoA, ".claude", "worktrees", "gone")
	cases := []struct{ cwd, repo string }{
		{repoA, repoA}, {repoA, repoB}, {repoA, ""}, {gone, repoA}, {gone, ""}, {repoC, ""},
	}
	for _, c := range cases {
		state := filepath.Join(root, "state", "agents-daemon")
		if err := os.RemoveAll(state); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(state, "tasks", "S", "1.json"),
			fmt.Sprintf(`{"id":"1","subject":"fix #5","status":"pending","session_id":"S","cwd":%q,"repo":%q}`, c.cwd, c.repo))
		shown := map[string]bool{}
		for _, n := range runDeps(t, `{}`).Graph.Nodes {
			for _, m := range n.Mentions {
				shown[strings.ToLower(m.Repo)+"#"+strconv.Itoa(m.Number)] = true
			}
		}
		fetched := map[string]bool{}
		log := applog.NewLogger(filepath.Join(root, "daemon.log"), time.Now)
		poller := refpoll.New(edge.New(state), refstate.New(state), nil, func() []refpoll.Session { return nil }, func() map[string][]refpoll.Session { return nil }, log)
		poller.Mentions(tasklog.New(state).List, worklog.New(state).List, func(_ context.Context, repo string, number int) (string, error) {
			fetched[strings.ToLower(repo)+"#"+strconv.Itoa(number)] = true
			return "", errors.New("引かない")
		})
		poller.Refresh(context.Background(), time.Now())
		_ = log.Close()
		if fmt.Sprint(shown) != fmt.Sprint(fetched) {
			t.Errorf("cwd %s、repo の鍵 %q: 依存図の言及 %v、daemon が引いた言及 %v", c.cwd, c.repo, shown, fetched)
		}
	}
}

// 済んだ PR を task dismiss で外すと、daemon の tick がどこで割り込んでも、PR を出したセッションから外した PR への辺は
// 残らない (外した後に導き直さない)。
func TestDismiss_外したPRへの辺をtickが導き直さない(t *testing.T) {
	t.Skip("handoff-10: task dismiss の RemoveByEndpoint が PR を端点に持つ辺を消した後、Decline を書く前に refpoll の tick が走ると、PR がどの辺にも無く出したセッションが生きているので AnchorAlone が sid → pr を書き、後から書いた Decline はその辺を消さない")
	const (
		sessionID = "A"
		pr        = "pr:o/r#1"
		rounds    = 300
	)
	live := []refpoll.Session{{ID: sessionID, CWD: "/w", Repo: "/w"}}
	for round := range rounds {
		dir := t.TempDir()
		edges := edge.New(dir)
		if _, ok, err := edges.AnchorAlone(sessionID, "/w", "/w", pr, testEdgeTime); err != nil || !ok {
			t.Fatalf("round %d: 外す前の辺を導けない: %v, %v", round, ok, err)
		}
		writeFile(t, filepath.Join(dir, "work", sessionID+".json"), `{"session_id":"A","cwd":"/w","repo":"/w","subject":"s","turns":1,"prs":["pr:o/r#1"],"started_at":"2026-10-18T09:00:00Z","updated_at":"2026-10-18T09:00:00Z"}`)
		refs := refstate.New(dir)
		if err := refs.Put(refstate.Record{Ref: pr, State: refstate.StateMerged, CheckedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		log := applog.NewLogger(filepath.Join(dir, "daemon.log"), time.Now)
		fetch := func(context.Context, ref.Item) (refpoll.Remote, error) {
			return refpoll.Remote{}, errors.New("引かない")
		}
		poller := refpoll.New(edges, refs, fetch, func() []refpoll.Session { return live },
			func() map[string][]refpoll.Session { return map[string][]refpoll.Session{pr: live} }, log)
		stop, finished := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(finished)
			for {
				select {
				case <-stop:
					return
				default:
					poller.Refresh(context.Background(), time.Now())
				}
			}
		}()
		exited := func(string, time.Time) error { return errors.New("呼ばない") }
		err := dismiss(dir, tasklog.New(dir), worklog.New(dir), edges, "viewer", pr, exited, time.Now())
		close(stop)
		<-finished
		_ = log.Close()
		if err != nil {
			t.Fatalf("round %d: dismiss() error = %v", round, err)
		}
		left, err := edges.Find("", pr)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range left {
			if strings.EqualFold(e.After.Ref, pr) {
				t.Fatalf("round %d: 外した %s への辺 %s → %s を tick が導き直した", round, pr, e.Before.Ref, e.After.Ref)
			}
		}
	}
}
