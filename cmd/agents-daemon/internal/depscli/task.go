package depscli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statecmd"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/edge"
	"github.com/usadamasa/agents-daemon/internal/eventlog"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/refstate"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// newTaskCmd は `agents-daemon task dismiss` を組み立てる。依存図のアプリが、終了したセッションのタスク (task:) か
// タスクの無いセッションの作業 (sid:、#368)、済んだ issue / PR (issue: / pr:) を一覧から外すのに使う (#337)。入力は stdin の JSON で受け、成功は {} を出す。
func newTaskCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "task", Short: "依存図に出るタスクと作業の記録を操作する"}
	dismiss := &cobra.Command{
		Use:   "dismiss",
		Short: "stdin の TaskDismissRequest で終了したセッションのタスクか作業の記録を消す",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, statecmd.Decoded("TaskDismissRequest", func(p apppath.Paths, req protocol.TaskDismissRequest) (any, error) {
				exited := func(sessionID string, after time.Time) error {
					return daemonstate.SessionExited(statefs.OS(), p, sessionID, after)
				}
				return struct{}{}, dismiss(eventlog.NewFS(statefs.OS(), p.StateDir()), tasklog.New(p.StateDir()), worklog.New(p.StateDir()), edge.New(p.StateDir()), refstate.New(p.StateDir()), req.SessionID, req.Ref, exited, time.Now())
			}))
		},
	}
	cmd.AddCommand(dismiss)
	return cmd
}

// dismiss は参照のタスク (task:) か作業 (sid:) の記録を消し、結果を出来事のログに書く。viewer は操作したセッション。
// sid: はそのセッションを端点に持つ辺も消す (#484)。済んだ issue / PR は、それを端点に持つ辺を消す。
func dismiss(events eventlog.Log, tasks tasklog.Store, works worklog.Store, edges edge.Store, refs refstate.Store, viewer, r string, exited func(string, time.Time) error, now time.Time) error {
	if _, ok := ref.ParseItem(r); ok {
		removed, err := dismissRef(refs, works, edges, r)
		if err != nil {
			_ = events.Record(viewer, "ref.dismiss.failed", []string{kv("ref", r), kv("reason", err)}, now)
			return err
		}
		_ = events.Record(viewer, "ref.dismiss", []string{kv("ref", r), kv("edges", removed)}, now)
		return nil
	}
	if sessionID, ok := ref.ParseSessionID(r); ok {
		removed, err := dismissSession(works, edges, sessionID, r, exited)
		if errors.Is(err, errDismissKept) {
			_ = events.Record(viewer, "work.dismiss.failed", []string{kv("ref", r), kv("reason", err)}, now)
			return nil
		}
		if err != nil {
			_ = events.Record(viewer, "work.dismiss.failed", []string{kv("ref", r), kv("reason", err)}, now)
			return err
		}
		_ = events.Record(viewer, "work.dismiss", []string{kv("from_session", sessionID), kv("edges", removed)}, now)
		return nil
	}
	sessionID, taskID, ok := ref.ParseTask(r)
	err := fmt.Errorf("参照 %q は task:<session_id>/<task_id> か sid:<session_id> か issue / PR の形でない", r)
	if ok {
		err = tasks.Dismiss(sessionID, taskID, exited)
	}
	if err != nil {
		_ = events.Record(viewer, "task.dismiss.failed", []string{kv("ref", r), kv("reason", err)}, now)
		return err
	}
	if _, kept := tasks.Get(sessionID, taskID); kept {
		_ = events.Record(viewer, "task.dismiss.failed", []string{kv("ref", r), kv("reason", errDismissKept)}, now)
		return nil
	}
	_ = events.Record(viewer, "task.dismiss", []string{kv("from_session", sessionID), kv("task", taskID)}, now)
	return nil
}

// dismissRef は写しが merged / closed の issue / PR を端点に持つ辺を消し、消した辺の数を返す。済んだ参照が after に
// 残る辺は sweep が消さないので、人が外す。済んでいない参照の辺は待ちが生きているので消さない。PR なら、消した辺の
// sid: と PR を出した記録のあるセッションからの組を「導かない」と記録し、次の tick がカードを戻さないようにする。
func dismissRef(refs refstate.Store, works worklog.Store, edges edge.Store, r string) (int, error) {
	list, err := refs.List()
	if err != nil {
		return 0, err
	}
	rec, found := list[r]
	if !found {
		return 0, fmt.Errorf("%s は済んでいない (状態を引いていない)", r)
	}
	if !refstate.Done(rec.State) {
		return 0, fmt.Errorf("%s は済んでいない (%s)", r, rec.State)
	}
	if it, _ := ref.ParseItem(r); it.Kind != "pr" {
		removed, err := edges.RemoveByEndpoint(r)
		return len(removed), err
	}
	recs, err := works.List()
	if err != nil {
		return 0, err
	}
	var authors []string
	for _, w := range recs {
		if slices.ContainsFunc(w.Prs, func(pr string) bool { return strings.EqualFold(pr, r) }) {
			authors = append(authors, w.SessionID)
		}
	}
	// 辺を消すのと「導かない」の記録は同じロックの中で行う (間に走った tick が導き直さない)。
	removed, err := edges.DismissPR(r, authors)
	return len(removed), err
}

// dismissSession は終了したセッションの作業の記録と、そのセッションを端点に持つ辺を消し、消した辺の数を返す。
// 作業の記録が無くても辺があれば外せる。終了の確認は何かを消す前に済ませ、確かめられなければ何も消さない。
func dismissSession(works worklog.Store, edges edge.Store, sessionID, r string, exited func(string, time.Time) error) (int, error) {
	found, err := edges.Find("", r)
	if err != nil {
		return 0, err
	}
	if len(found) > 0 {
		if err := exited(sessionID, found[len(found)-1].CreatedAt); err != nil {
			return 0, fmt.Errorf("セッション %s の辺は消さない: %w", sessionID, err)
		}
	}
	if _, ok := works.Get(sessionID); ok || len(found) == 0 {
		if err := works.Dismiss(sessionID, exited); err != nil {
			return 0, err
		}
		// 確かめた後に記録が書き換わった (resume した) なら、記録を残した Dismiss に合わせて辺も残す。
		if _, kept := works.Get(sessionID); kept {
			return 0, errDismissKept
		}
	}
	removed, err := edges.RemoveByEndpoint(r)
	return len(removed), err
}

// errDismissKept は、終了を確かめた後に記録が書き換わった (resume した) ので消さなかったこと。利用者には成功で返し、
// ログにだけ理由を残す。
var errDismissKept = errors.New("終了を確かめた後に記録が書き換わった (resume した) ので消さずに残した")
