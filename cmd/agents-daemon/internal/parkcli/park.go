// Package parkcli はパーキングロットのコマンド (メモを置く・書き換える・一覧する park と、メモを渡す先の
// セッションを起こす spawn、セッションの入力欄に文面を打つ tell、セッションの pane を Rex.app に表示させる focus、起きたタブの名前を付け直す tab-label) の組み立てを持つ。
package parkcli

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/usadamasa/agents-daemon/cmd/agents-daemon/internal/statecmd"
	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/parkhand"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/tell"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// Commands は root に登録するコマンド。
func Commands() []*cobra.Command {
	return []*cobra.Command{newParkCmd(), newSpawnCmd(), newSpawnedSessionCmd(), newTellCmd(), newFocusCmd(), newTabLabelCmd()}
}

// newParkCmd は `agents-daemon park add|set|take|release|list|discard|withdraw|adopt|hand` を組み立てる (parking、parkhand)。
// 入力は stdin の JSON で受け、結果は JSON で stdout に出す。
func newParkCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "park", Short: "パーキングロット (脇のメモ) を置く・書き換える・一覧する"}
	sub := func(use, short string, fn func(apppath.Paths, io.Reader) (any, error)) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, fn)
		}}
	}
	// add は読めなかった入力も park.failed に書く (model が park の tool に書いた欄の誤りを後から追えるように)。
	add := sub("add", "stdin の ParkAddRequest でメモを置き、ParkAdded を出す", func(p apppath.Paths, stdin io.Reader) (any, error) {
		var req protocol.ParkAddRequest
		if err := protocol.Decode(stdin, "ParkAddRequest", &req); err != nil {
			parkFailed(p.StateDir(), time.Now(), "add", "", err)
			return nil, err
		}
		cwd, err := statecmd.Cwd(req.CWD)
		if err != nil {
			return nil, err
		}
		return parkAdd(p.StateDir(), parking.New(p.StateDir()), req, cwd, tasklog.New(p.StateDir()), time.Now())
	})
	set := sub("set", "stdin の ParkSetRequest でメモの status を書き換え、ParkingItem を出す", statecmd.Decoded("ParkSetRequest", func(p apppath.Paths, req protocol.ParkSetRequest) (any, error) {
		dest := ""
		switch {
		case req.ToSession != "":
			dest = parking.ToSession(req.ToSession)
		case req.ToRepo != "":
			dest = parking.ToRepo(req.ToRepo)
		case req.ToIssue != "":
			dest = parking.ToIssue(req.ToIssue)
		}
		return parkSet(p.StateDir(), parking.New(p.StateDir()), req.SessionID, req.ID, req.Status, req.From, dest, unlessTaken(p, req.Force), time.Now())
	}))
	take := sub("take", "stdin の ParkTakeRequest で open のメモの着手をセッションに取らせ、ParkingItem を出す", statecmd.Decoded("ParkTakeRequest", func(p apppath.Paths, req protocol.ParkTakeRequest) (any, error) {
		return parkTake(p.StateDir(), parking.New(p.StateDir()), req.SessionID, req.ID, visiblePanes(p), time.Now())
	}))
	release := sub("release", "stdin の ParkTakeRequest でセッションが取った着手を返し、ParkingItem を出す", statecmd.Decoded("ParkTakeRequest", func(p apppath.Paths, req protocol.ParkTakeRequest) (any, error) {
		return parkRelease(p.StateDir(), parking.New(p.StateDir()), req.SessionID, req.ID, time.Now())
	}))
	list := sub("list", "stdin の ParkListRequest で絞ったメモを ParkingItemList で出す", statecmd.Decoded("ParkListRequest", func(p apppath.Paths, req protocol.ParkListRequest) (any, error) {
		repo := req.Repo
		if req.Here {
			cwd, err := statecmd.Cwd(req.CWD)
			if err != nil {
				return nil, err
			}
			repo = gitrepo.RepoKey(cwd)
		}
		items, err := parking.New(p.StateDir()).Find(repo, req.Status)
		return protocol.ParkingItemList(items), err
	}))
	discard := sub("discard", "stdin の ParkDiscardRequest で古い open のメモを discarded にし、捨てたメモを ParkingItemList で出す", statecmd.Decoded("ParkDiscardRequest", func(p apppath.Paths, req protocol.ParkDiscardRequest) (any, error) {
		items, err := parkDiscard(p.StateDir(), parking.New(p.StateDir()), req.SessionID, req.Days, time.Now())
		return protocol.ParkingItemList(items), err
	}))
	withdraw := sub("withdraw", "stdin の ParkWithdrawRequest で、そのセッションだけが置いた open のメモを discarded にし、ParkingItem を出す", statecmd.Decoded("ParkWithdrawRequest", func(p apppath.Paths, req protocol.ParkWithdrawRequest) (any, error) {
		return parkWithdraw(p.StateDir(), parking.New(p.StateDir()), req.SessionID, req.ID, time.Now())
	}))
	adopt := sub("adopt", "stdin の ParkAdoptRequest で終了したセッションの未完了のタスク (task:) かタスクの無いセッションの作業 (sid:) をメモにし、ParkAdded を出す", statecmd.Decoded("ParkAdoptRequest", func(p apppath.Paths, req protocol.ParkAdoptRequest) (any, error) {
		exited := func(sessionID string, after time.Time) error {
			return daemonstate.SessionExited(statefs.OS(), p, sessionID, after)
		}
		if sessionID, ok := ref.ParseSessionID(req.Ref); ok {
			return parkAdoptWork(p.StateDir(), parking.New(p.StateDir()), worklog.New(p.StateDir()), req.SessionID, sessionID, exited, time.Now())
		}
		sessionID, taskID, ok := ref.ParseTask(req.Ref)
		if !ok {
			return nil, fmt.Errorf("参照 %q は task:<session_id>/<task_id> か sid:<session_id> の形でない", req.Ref)
		}
		return parkAdopt(p.StateDir(), parking.New(p.StateDir()), tasklog.New(p.StateDir()), req.SessionID, sessionID, taskID, exited, time.Now())
	}))
	cmd.AddCommand(add, set, take, release, list, discard, withdraw, adopt, newParkHandCmd())
	return cmd
}

// visiblePanes は着手の判定に使う、daemon から pane の見えるセッションの読み方。
func visiblePanes(p apppath.Paths) parking.Panes {
	return func() (map[string]bool, error) { return daemonstate.VisibleSessions(statefs.OS(), p) }
}

// unlessTaken は parkSet に渡す着手の検査。force なら検査しない (nil)。
func unlessTaken(p apppath.Paths, force bool) parking.Panes {
	if force {
		return nil
	}
	return visiblePanes(p)
}

// newParkHandCmd は `agents-daemon park hand` を組み立てる (parkhand)。rex を叩くので、実行されるコマンド自身の
// Context を渡す (親の park の Context は cobra が埋めない)。
func newParkHandCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hand",
		Short: "stdin の ParkHandRequest で open のメモを取り、生きているセッション (tell) か新しく起こすセッション (spawn) へ渡し、ParkHandResult を出す",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return statecmd.Run(cmd, statecmd.Decoded("ParkHandRequest", func(p apppath.Paths, req protocol.ParkHandRequest) (any, error) {
				runner, err := newHandRunner(p, req.SessionID, req.Force)
				if err != nil {
					return nil, err
				}
				res, err := runner.Run(cmd.Context(), req)
				parkHand(p.StateDir(), req, res, err, time.Now())
				if err != nil {
					return nil, err
				}
				recordHand(p.StateDir(), operatingSession(os.Getenv), req, res, time.Now())
				return res, nil
			}))
		},
	}
}

// newHandRunner は park hand の手段をつなぐ。取る・戻すは park set と同じ書き換えとログ (parkSet)、送るのは tell と spawn。
// force なら、生きているセッションが着手したメモも取る。
func newHandRunner(p apppath.Paths, viewer string, force bool) (parkhand.Runner, error) {
	store := parking.New(p.StateDir())
	teller, err := newTellRunner(p)
	if err != nil {
		return parkhand.Runner{}, err
	}
	return parkhand.Runner{
		Memo: store.Get,
		Set: func(id, status, from, to string) error {
			_, err := parkSet(p.StateDir(), store, viewer, id, status, from, to, unlessTaken(p, force), time.Now())
			return err
		},
		Tell: func(ctx context.Context, sessionID, text string) (protocol.TellResult, error) {
			res, err := teller.Run(ctx, tell.Request{ToSession: sessionID, Text: text})
			tellSent(p.StateDir(), viewer, sessionID, res.PaneID, err, time.Now())
			return res, err
		},
		Spawn: func(ctx context.Context, repo, prompt string) (protocol.SpawnResult, error) {
			return spawnSession(ctx, p, handSpawnRequest(repo, prompt))
		},
		SessionNames: func() map[string]string {
			names, _ := sessioncontext.New(p.StateDir()).ListSessionNames()
			return names
		},
		SessionRepo: func(sessionID string) string {
			// 宛先の候補は依存図が同じ status.json から出すので、daemon が動いていれば引ける。
			_, snap, _ := daemonstate.Running(statefs.OS(), p)
			return paneRepo(snap, sessionID, gitrepo.RepoKey)
		},
	}, nil
}

// paneRepo は status.json の pane からセッションの cwd を引き、key (gitrepo.RepoKey) で repo の鍵にする。
// メモの repo と同じ鍵なので、worktree で動くセッションも main の checkout の repo になる。pane が無ければ空。
func paneRepo(snap *daemonstate.StatusSnapshot, sessionID string, key func(cwd string) string) string {
	if snap == nil {
		return ""
	}
	for _, pane := range snap.Panes {
		if pane.SessionID == sessionID && pane.CWD != "" {
			return key(pane.CWD)
		}
	}
	return ""
}
