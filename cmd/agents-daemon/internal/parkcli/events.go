package parkcli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/usadamasa/agents-daemon/internal/eventlog"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/tasklog"
	"github.com/usadamasa/agents-daemon/internal/worklog"
)

// park の出来事 (eventlog の package doc の一覧) を、park の操作の結果から組んで書く。
// eventlog に持たせないのは、eventlog が tasklog と parking を import しないため (tasklog の Ca を増やさない)。

// parkAdd は req で s.Park を走らせ、結果をログに書く (park add)。cwd は置いたセッションの cwd。
func parkAdd(stateDir string, s parking.Store, req protocol.ParkAddRequest, cwd string, tasks tasklog.Store, now time.Time) (parking.Added, error) {
	added, err := s.Park(parking.Request{Entry: req.Memo, SessionID: req.SessionID}, cwd, tasks, now)
	if err != nil {
		parkFailed(stateDir, now, "add", req.SessionID, err)
		return added, err
	}
	fields := []string{kv("memo", added.Item.ID), kv("created", added.Created)}
	// 同じ置き方をまとめたときは sources に足さないので、最後の source では今回のタスクを引けない。
	if task := tasks.ActiveTaskID(req.SessionID); task != "" {
		fields = append(fields, kv("task", task))
	}
	_ = eventlog.Record(stateDir, req.SessionID, "park.add", fields, now)
	return added, nil
}

// parkSet は s.Set を走らせ、status の変化を書く (park set)。session は操作したセッションで、ログに添える。
// dest は handed にするときの宛先 (parking.ToSession / ToRepo / ToIssue)。宛先はログに書かない (repo のパスを残さない)。
// panes は着手の検査 (parking.SetUnlessTaken) に使う。nil なら検査せずに書き換える。
func parkSet(stateDir string, s parking.Store, session, id, status, expect, dest string, panes parking.Panes, now time.Time) (parking.Item, error) {
	set := s.Set
	if panes != nil {
		set = func(id, status, from, to string) (parking.Item, string, error) {
			return s.SetUnlessTaken(id, status, from, to, panes)
		}
	}
	item, from, err := set(id, status, expect, dest)
	if err != nil {
		parkFailed(stateDir, now, "set", session, err, kv("memo", id))
		return item, err
	}
	_ = eventlog.Record(stateDir, session, "park.set", []string{kv("memo", id), kv("from", from), kv("to", status)}, now)
	return item, nil
}

// parkTake は s.Take を走らせ、着手したことを書く (park take)。断ったことは park.failed に残る。
func parkTake(stateDir string, s parking.Store, session, id string, panes parking.Panes, now time.Time) (parking.Item, error) {
	item, err := s.Take(id, session, panes)
	return parkTaken(stateDir, "take", session, id, item, err, now)
}

// parkRelease は s.Release を走らせ、着手を返したことを書く (park release)。
func parkRelease(stateDir string, s parking.Store, session, id string, now time.Time) (parking.Item, error) {
	item, err := s.Release(id, session)
	return parkTaken(stateDir, "release", session, id, item, err, now)
}

func parkTaken(stateDir, op, session, id string, item parking.Item, err error, now time.Time) (parking.Item, error) {
	if err != nil {
		parkFailed(stateDir, now, op, session, err, kv("memo", id))
		return item, err
	}
	_ = eventlog.Record(stateDir, session, "park."+op, []string{kv("memo", id)}, now)
	return item, nil
}

// parkWithdraw は s.Withdraw を走らせ、取り下げたメモを書く (park withdraw)。
func parkWithdraw(stateDir string, s parking.Store, session, id string, now time.Time) (parking.Item, error) {
	item, err := s.Withdraw(id, session)
	if err != nil {
		parkFailed(stateDir, now, "withdraw", session, err, kv("memo", id))
		return item, err
	}
	_ = eventlog.Record(stateDir, session, "park.withdraw", []string{kv("memo", id)}, now)
	return item, nil
}

// parkDiscard は s.DiscardBefore を走らせ、捨てたメモの id を書く (park discard)。id を書くのは、まとめて捨てたものを
// park set で open に戻せるようにするため。
func parkDiscard(stateDir string, s parking.Store, session string, days int, now time.Time) ([]parking.Item, error) {
	if days < 1 {
		err := fmt.Errorf("days は 1 以上 (%d)", days)
		parkFailed(stateDir, now, "discard", session, err, kv("days", days))
		return nil, err
	}
	items, err := s.DiscardBefore(now.Add(-time.Duration(days) * 24 * time.Hour))
	if err != nil {
		parkFailed(stateDir, now, "discard", session, err, kv("days", days))
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	_ = eventlog.Record(stateDir, session, "park.discard", []string{kv("days", days), kv("memos", len(items)), kv("ids", strings.Join(ids, ","))}, now)
	return items, nil
}

// errAdoptKept は、終了を確かめた後に記録が書き換わった (resume した) ので、メモにせず記録も残したことのログの理由。
var errAdoptKept = errors.New("終了を確かめた後に記録が書き換わった (resume した) ので、移さずに残した")

// parkAdopt は s.Adopt を走らせ、移したタスクとメモを書く (park adopt)。exited はセッションが終了したと確かめる
// (daemonstate.SessionExited)。viewer は操作したセッションで、ログに添える。
func parkAdopt(stateDir string, s parking.Store, tasks tasklog.Store, viewer, sessionID, taskID string, exited func(string, time.Time) error, now time.Time) (parking.Added, error) {
	added, err := s.Adopt(sessionID, taskID, tasks, exited, now)
	if err != nil {
		parkFailed(stateDir, now, "adopt", viewer, err, kv("from_session", sessionID), kv("task", taskID))
		return added, err
	}
	if added.Item.ID == "" {
		parkFailed(stateDir, now, "adopt", viewer, errAdoptKept, kv("from_session", sessionID), kv("task", taskID))
		return added, nil
	}
	fields := []string{kv("from_session", sessionID), kv("task", taskID), kv("memo", added.Item.ID), kv("created", added.Created)}
	_ = eventlog.Record(stateDir, viewer, "park.adopt", fields, now)
	return added, nil
}

// parkAdoptWork は s.AdoptWork を走らせ、移した作業とメモを書く (park adopt、work=true)。exited と viewer は parkAdopt と同じ。
func parkAdoptWork(stateDir string, s parking.Store, works worklog.Store, viewer, sessionID string, exited func(string, time.Time) error, now time.Time) (parking.Added, error) {
	added, err := s.AdoptWork(sessionID, works, exited, now)
	if err != nil {
		parkFailed(stateDir, now, "adopt", viewer, err, kv("from_session", sessionID), kv("work", true))
		return added, err
	}
	if added.Item.ID == "" {
		parkFailed(stateDir, now, "adopt", viewer, errAdoptKept, kv("from_session", sessionID), kv("work", true))
		return added, nil
	}
	fields := []string{kv("from_session", sessionID), kv("work", true), kv("memo", added.Item.ID), kv("created", added.Created)}
	_ = eventlog.Record(stateDir, viewer, "park.adopt", fields, now)
	return added, nil
}

// parkHand は park hand の結果を書く (park.hand)。取れなかった (err) ときも書く。取る・戻すの park.set と、送った tell は
// それぞれの行が別に残る。
func parkHand(stateDir string, req protocol.ParkHandRequest, res protocol.ParkHandResult, err error, now time.Time) {
	fields := []string{kv("memo", req.ID), kv("intent", req.Intent)}
	if req.ToRepo != "" {
		fields = append(fields, kv("repo", req.ToRepo))
	}
	if res.To != "" {
		fields = append(fields, kv("to", res.To))
	}
	switch {
	case err != nil:
		fields = append(fields, kv("delivered", false), kv("reason", err))
	case res.Delivered:
		fields = append(fields, kv("delivered", true), kv("status", res.Status))
	default:
		fields = append(fields, kv("delivered", false), kv("status", res.Status), kv("reason", res.Reason))
	}
	_ = eventlog.Record(stateDir, req.SessionID, "park.hand", fields, now)
}

// tellSent は tell の結果を書く (tell)。session は操作した主体、to は宛先のセッション、pane は打った pane (文面を打つ
// 前に止めたときは空)。文面は書かない。
func tellSent(stateDir, session, to, pane string, err error, now time.Time) {
	fields := []string{kv("to", to)}
	if pane != "" {
		fields = append(fields, kv("pane", pane))
	}
	if err != nil {
		fields = append(fields, kv("delivered", false), kv("reason", err))
	} else {
		fields = append(fields, kv("delivered", true))
	}
	_ = eventlog.Record(stateDir, session, "tell", fields, now)
}

// focusShown は focus の結果を書く (focus)。session は操作した主体、to は表示させたセッション、pane は表示させた pane
// (表示させなかったときは空)。
func focusShown(stateDir, session, to, pane string, err error, now time.Time) {
	fields := []string{kv("to", to)}
	if pane != "" {
		fields = append(fields, kv("pane", pane))
	}
	if err != nil {
		fields = append(fields, kv("shown", false), kv("reason", err))
	} else {
		fields = append(fields, kv("shown", true))
	}
	_ = eventlog.Record(stateDir, session, "focus", fields, now)
}

// parkFailed は park の操作の失敗を書く。op を先頭に、session、extra、reason の順に並べる。
func parkFailed(stateDir string, now time.Time, op, session string, err error, extra ...string) {
	fields := []string{kv("op", op)}
	if session != "" {
		fields = append(fields, kv("session", session))
	}
	fields = append(append(fields, extra...), kv("reason", err))
	_ = eventlog.Record(stateDir, "", "park.failed", fields, now)
}

func kv(key string, value any) string {
	return key + "=" + fmt.Sprint(value)
}
