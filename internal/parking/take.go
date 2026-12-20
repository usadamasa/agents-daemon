package parking

import (
	"fmt"
	"path/filepath"

	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// 着手 (taken_by) は、open のメモの件を直すセッションを 1 つに絞る印。ファイルのメモの通知は同じメモを複数のセッションへ
// 伝えるので、直す前に取らせる (models/handoff/MemoFix.tla)。
//   - 取れるのは 1 つのセッションだけで、status は open のまま動かない。直し終えずに終わったメモは open に残る
//   - 取ったセッションの pane が無くなったら (終了したら) ほかが取り直せる。生きている間は、直さずに忘れていても外さない
//     (外すと 2 人目が直し始める)。人は `park set` の status open で外せる
//   - 生きていても status.json に載らないセッション (rex の外、claude -p) は取れない。取らせると、終了したと見なされて
//     生きたまま取り直される
//   - 終了したセッションを resume すると、取り直された後に続きを直しうる (MemoFixResume.cfg、受け入れた限界)

// Panes は動いている daemon が pane を見ているセッションを返す (daemonstate.VisibleSessions)。誰が生きているか
// 分からなければエラー。
type Panes func() (map[string]bool, error)

// Take は sessionID のセッションにメモ id の着手を取らせ、書いた後のメモを返す。既に取っていればそのまま通る。
// pane の一覧はロックの中で読む。ロックの外で読むと、読んだ後に現れて着手したセッションを終了したと見なす。
func (s Store) Take(id, sessionID string, panes Panes) (Item, error) {
	return s.change(id, func(item *Item) error {
		if item.Status != StatusOpen {
			return fmt.Errorf("メモ %s の status は %s なので着手しない (着手できるのは open のメモだけ)", id, item.Status)
		}
		visible, err := panes()
		if err != nil {
			return fmt.Errorf("メモ %s に着手できるか分からない: %w", id, err)
		}
		if !visible[sessionID] {
			return fmt.Errorf("セッション %s は daemon から見えないので、メモ %s に着手させない (rex の block の外のセッションか、起きた直後)", sessionID, id)
		}
		if err := untakenBy(*item, sessionID, visible); err != nil {
			return err
		}
		item.TakenBy = sessionID
		return nil
	})
}

// Release は sessionID のセッションが取った着手を返し、書いた後のメモを返す。
func (s Store) Release(id, sessionID string) (Item, error) {
	return s.change(id, func(item *Item) error {
		if item.TakenBy == "" || item.TakenBy != sessionID {
			return fmt.Errorf("メモ %s にセッション %s は着手していない", id, sessionID)
		}
		item.TakenBy = ""
		return nil
	})
}

// SetUnlessTaken は Set と同じ書き換えを、handed にするときだけ、宛先でない生きているセッションが着手していなければ行う。
// 着手した本人宛ての handed (直し終えた) は通る。誰が生きているか分からなければ、着手されたメモは渡さない。
func (s Store) SetUnlessTaken(id, status, from, to string, panes Panes) (Item, string, error) {
	return s.set(id, status, from, to, func(item Item) error {
		dest, _ := Destination(to)
		if status != StatusHanded || item.TakenBy == "" || item.TakenBy == dest {
			return nil
		}
		visible, err := panes()
		if err != nil {
			return fmt.Errorf("メモ %s に着手したセッション %s が終了したか分からない: %w", id, item.TakenBy, err)
		}
		return untakenBy(item, dest, visible)
	})
}

// untakenBy は、sessionID 以外の生きているセッションが着手していればエラーを返す。
func untakenBy(item Item, sessionID string, visible map[string]bool) error {
	if item.TakenBy == "" || item.TakenBy == sessionID || !visible[item.TakenBy] {
		return nil
	}
	return fmt.Errorf("メモ %s はセッション %s が着手している", item.ID, item.TakenBy)
}

// change はロックの中でメモ id を読み、fn が通れば書いて返す。
func (s Store) change(id string, fn func(*Item) error) (Item, error) {
	if s.Dir == "" {
		return Item{}, errNoDir
	}
	if !statefile.ValidSessionID(id) {
		return Item{}, fmt.Errorf("id %q はファイル名に使えない", id)
	}
	var item Item
	err := s.locked(func(dir string) error {
		var ok bool
		if item, ok = s.readItem(filepath.Join(dir, id+".json")); !ok {
			return fmt.Errorf("メモ %s が無い", id)
		}
		if err := fn(&item); err != nil {
			return err
		}
		return s.write(dir, item)
	})
	return item, err
}
