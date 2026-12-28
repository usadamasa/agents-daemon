// Package parking は agent がタスクの途中で見つけた脇のメモ (パーキングロット、#89) を XDG state 配下に
// 置く (#121)。置くのは `agents-daemon park add`、取り出すのは依存図のアプリ (`deps`) とファイルのメモの通知 (`park list`)。
//
//	parking/<id>.json   1 件 1 ファイル
//
// repo と正規化した title が同じ open のメモがあれば、新しいメモを作らずに sources へ足す。同じ置き方が二重に
// 走ってもメモは増えない (Idempotent Receiver)。
package parking

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/ref"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// メモの出自。
const (
	// OriginPlaced は model が park tool (park add) で置いたメモ。
	OriginPlaced = "placed"
	// OriginAdopted は終了したセッションに残った未完了のタスクをアプリの操作 (park adopt) で移したメモ。
	OriginAdopted = "adopted"
)

// 宛先 (Item.HandedTo) の形。peer と self は sid:<session_id>、新しく起こすセッションは起こす先の repo:<絶対パス>、
// 起票した issue は ref の issue の参照 (issue:<owner>/<repo>#<番号>)。
const (
	destinationSession = "sid:"
	destinationRepo    = "repo:"
	destinationIssue   = destinationIssueKind + ":"
	// destinationIssueKind は ref.Item の Kind。pr: の参照は宛先にしない。
	destinationIssueKind = "issue"
)

// ToSession は session ID のセッションへ渡すときの宛先。
func ToSession(sessionID string) string { return destinationSession + sessionID }

// ToRepo は repo で新しく起こすセッションへ渡すときの宛先。起こしたセッションの ID は渡した後に分かるので、
// 宛先は起こす先の repo のまま書き直さない (取ってから書き直すまでの間に宛先の違うメモが見えるのを避ける)。
func ToRepo(path string) string { return destinationRepo + path }

// ToIssue は起票した issue へ渡すときの宛先。issue は <owner>/<repo>#<番号>。セッションへは届けず、メモが
// どの issue になったかを残す (#774)。
func ToIssue(issue string) string { return destinationIssue + issue }

// DestinationIssue は宛先 (Item.HandedTo) が issue ならその参照 (ref の issue:<owner>/<repo>#<番号>) を返す。
// issue の宛先でなければ空。
func DestinationIssue(to string) string {
	if it, ok := ref.ParseItem(to); ok && it.Kind == destinationIssueKind {
		return to
	}
	return ""
}

// Destination は宛先 (Item.HandedTo) を session ID か repo のパスに分ける。どちらの形でもなければ両方とも空
// (issue の宛先は DestinationIssue で見る)。
func Destination(to string) (sessionID, repo string) {
	if id, ok := strings.CutPrefix(to, destinationSession); ok {
		return id, ""
	}
	if path, ok := strings.CutPrefix(to, destinationRepo); ok {
		return "", path
	}
	return "", ""
}

const (
	StatusOpen      = "open"
	StatusHanded    = "handed"
	StatusDiscarded = "discarded"
)

// 保持期間。消すのは daemon の housekeeping (Prune) で、mtime で判定する。同じメモが置き直されると
// sources への追記で mtime が進むので、open の期間はそこから数え直す。
const (
	// OpenRetention は open のメモを残す期間。週次の棚卸しを 10 回逃しても残る長さ。それより古い
	// 脇のメモは文脈が失われている。
	OpenRetention = 90 * 24 * time.Hour
	// ClosedRetention は handed / discarded のメモを残す期間。「最近片付けたもの」として見えれば足りる。
	ClosedRetention = 7 * 24 * time.Hour
	// StaleAfter は open のメモを「古い」とみなす、最後に置かれてからの期間。週次の棚卸しを 4 回越したメモは文脈が
	// 薄れている。housekeeping が OpenRetention で黙って消す前に、依存図のアプリで人が見て捨てる区切り
	// (`deps` の stale_memo_days、park discard の days)。保持期間の間の関係は `daemon/retention_test.go`。
	StaleAfter = 30 * 24 * time.Hour
)

// errNoDir は置き場所の無い (ゼロ値の) Store への書き込み。
var errNoDir = errors.New("parking の置き場所が無い")

// lockFile は parking/ で add と Set を直列にするロック。まとめる判定と書き込みの間に
// 別の park add が割り込んで同じメモが 2 つできるのを防ぐ。
const lockFile = ".lock"

// 記録の形は protocol の schema が持つ (park の出力と同じ形)。Title は人が書いた形 (前後の空白だけ落とす) で、
// 同じメモかの判定は normalize した鍵で見る。Origin は同じメモにまとめても最初のメモのまま。
type (
	// Entry は置く側が決める中身。
	Entry = protocol.Memo
	// Source はメモを置いたときのセッションと、そのとき進行中だったタスク。
	Source = protocol.ParkingItemSource
	// Item は置かれたメモ 1 つの記録。
	Item = protocol.ParkingItem
)

// itemOf は e の中身で新しいメモの記録を組む。
func itemOf(id, repo string, e Entry, origin string, src Source) Item {
	return Item{
		ID: id, Repo: repo, Title: e.Title, Detail: e.Detail, Files: e.Files, DefaultTaken: e.DefaultTaken,
		Origin: origin, Sources: []Source{src}, Status: StatusOpen,
	}
}

// Store は parking/ の置き場所を持つ。ゼロ値は Dir が空で、書き込みはエラー、読み込みは空になる。
type Store struct {
	FS  statefs.FS
	Dir string
	// repoKey は cwd の repo の鍵を求める (テストが git を起こさずに差し替える継ぎ目)。
	repoKey func(cwd string) string
}

// New は XDG state ディレクトリ (apppath.Paths.StateDir) から置き場所を導出する。
func New(stateDir string) Store {
	return NewFS(statefs.OS(), stateDir)
}

// NewFS は fsys の上の stateDir から置き場所を導出する。
func NewFS(fsys statefs.FS, stateDir string) Store {
	return Store{FS: fsys, Dir: filepath.Join(stateDir, "parking"), repoKey: gitrepo.RepoKey}
}

// Added は Park と Adopt の結果。置いた側が「既に置かれていたメモ」と伝えられるよう、新しく作ったかを持つ。
type Added = protocol.ParkAdded

// add はメモを置く。同じメモが open であれば src を sources に足し (同じ session、task、detail の組は足さない)、
// 無ければ origin の出自で新しいメモを作る。同じメモかは repo と title で見て、出自は見ない (同じ脇の話題を
// 2 つに分けない)。書いた後のメモを返す。
func (s Store) add(repo string, e Entry, origin string, src Source) (Added, error) {
	if s.Dir == "" {
		return Added{}, errors.New("parking の置き場所が無い")
	}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		return Added{}, errors.New("title が空")
	}
	if !statefile.ValidSessionID(src.SessionID) {
		return Added{}, fmt.Errorf("session ID %q はファイル名に使えない", src.SessionID)
	}
	var added Added
	err := s.locked(func(dir string) error {
		key := normalize(e.Title)
		for _, existing := range s.readDir(dir) {
			if existing.Status == StatusOpen && existing.Repo == repo && normalize(existing.Title) == key {
				if e.Detail != existing.Detail {
					src.Detail = e.Detail
				}
				if !hasSource(existing.Sources, src) {
					existing.Sources = append(existing.Sources, src)
				}
				added = Added{Item: existing}
				return s.write(dir, existing)
			}
		}
		id, err := newID(src.At)
		if err != nil {
			return err
		}
		added = Added{Created: true, Item: itemOf(id, repo, e, origin, src)}
		return s.write(dir, added.Item)
	})
	return added, err
}

// Set はメモ id の status を書き換え、書いた後のメモと書き換える前の status を返す。
// from が空でなければ、ファイルの status が from のときだけ書き換える (違えばエラー)。読んでから書くまでロックの中なので、
// 同じメモを 2 つのセッションが同時に取ろうとしても通るのは 1 つだけ (models/handoff の Claim)。
// handed へは from に依らず open からだけ移す (渡した後のメモを別の宛先へ渡し直さない)。
// to は宛先で、handed にするときは要り、それ以外では渡さない。宛先は status と同じ書き込みで書き、handed でなくなれば
// 空にする (別の書き込みにすると宛先の無い handed が見える。models/handoff の HandedHasDestination)。
// 着手 (taken_by) は見ずに消す。着手を見るのは SetUnlessTaken。
func (s Store) Set(id, status, from, to string) (Item, string, error) {
	return s.set(id, status, from, to, func(Item) error { return nil })
}

// set は Set の書き換えを、ロックの中で読んだメモが allow を通るときだけ行う。
func (s Store) set(id, status, from, to string, allow func(Item) error) (Item, string, error) {
	if s.Dir == "" {
		return Item{}, "", errNoDir
	}
	if err := validStatus(status); err != nil {
		return Item{}, "", err
	}
	if from != "" {
		if err := validStatus(from); err != nil {
			return Item{}, "", err
		}
	}
	if err := validDestination(status, to); err != nil {
		return Item{}, "", err
	}
	var before string
	item, err := s.change(id, func(item *Item) error {
		if from != "" && item.Status != from {
			return fmt.Errorf("メモ %s の status は %s (期待 %s) なので書き換えない", id, item.Status, from)
		}
		if status == StatusHanded && item.Status != StatusOpen {
			return fmt.Errorf("メモ %s の status は %s なので渡さない (渡せるのは open のメモだけ)", id, item.Status)
		}
		if err := allow(*item); err != nil {
			return err
		}
		before, item.Status, item.HandedTo, item.TakenBy = item.Status, status, to, ""
		return nil
	})
	return item, before, err
}

// Withdraw は sessionID のセッションが置いた open のメモ id を discarded にし、書いた後のメモを返す。置いた本人が
// 前提の消えたメモを取り下げる経路 (park tool の unpark)。sources のどれかがほかのセッションなら、そのセッションの
// 前提はまだ残りうるので書き換えない。open だけを書き換えるので、アプリの「捨てる」と同じ遷移になる (models/handoff の
// Discard)。
func (s Store) Withdraw(id, sessionID string) (Item, error) {
	if sessionID == "" {
		return Item{}, errors.New("session ID が空")
	}
	return s.change(id, func(item *Item) error {
		switch item.Status {
		case StatusOpen:
		case StatusHanded:
			// handed のメモはアプリの一覧に出ず、渡した先のタスクの詳細にだけ出る。タスクを閉じればどこにも出なくなる。
			return fmt.Errorf("メモ %s は渡した後 (handed) なので書き換えない。このメモからタスクを作っていれば、そのタスクを TaskUpdate で閉じる", id)
		default:
			return fmt.Errorf("メモ %s の status は %s なので取り下げない (取り下げられるのは open だけ)", id, item.Status)
		}
		for _, src := range item.Sources {
			if src.SessionID != sessionID {
				return fmt.Errorf("メモ %s はこのセッションだけが置いたメモではないので取り下げない。依存図のアプリの「捨てる」で捨てる", id)
			}
		}
		item.Status, item.TakenBy = StatusDiscarded, ""
		return nil
	})
}

// DiscardBefore は open のメモのうち、最後に置かれた時刻 (sources の最大の at) が before より前の
// ものを discarded にし、捨てたメモを id の順に返す。該当なしは空の配列。アプリの「古いメモをまとめて捨てる」が
// 呼び、「古い」の日数は呼び出し側 (アプリ) が持つ。
func (s Store) DiscardBefore(before time.Time) ([]Item, error) {
	if s.Dir == "" {
		return nil, errors.New("parking の置き場所が無い")
	}
	discarded := []Item{}
	err := s.locked(func(dir string) error {
		for _, item := range s.readDir(dir) {
			if item.Status != StatusOpen || !lastPlacedAt(item).Before(before) {
				continue
			}
			item.Status, item.TakenBy = StatusDiscarded, ""
			if err := s.write(dir, item); err != nil {
				return err
			}
			discarded = append(discarded, item)
		}
		return nil
	})
	return discarded, err
}

// lastPlacedAt はメモが最後に置かれた時刻。置き直されたメモは足した source の時刻で見る。
func lastPlacedAt(item Item) time.Time {
	var last time.Time
	for _, src := range item.Sources {
		if src.At.After(last) {
			last = src.At
		}
	}
	return last
}

// list はメモを id の順 (置いた順) に返す。壊れたファイルは読み飛ばす。
func (s Store) list() ([]Item, error) {
	if s.Dir == "" {
		return nil, nil
	}
	return s.readDir(s.Dir), nil
}

// Get はメモ id の記録を返す。無ければエラー。
func (s Store) Get(id string) (Item, error) {
	if s.Dir == "" {
		return Item{}, errors.New("parking の置き場所が無い")
	}
	if !statefile.ValidSessionID(id) {
		return Item{}, fmt.Errorf("id %q はファイル名に使えない", id)
	}
	item, ok := s.readItem(filepath.Join(s.Dir, id+".json"))
	if !ok {
		return Item{}, fmt.Errorf("メモ %s が無い", id)
	}
	return item, nil
}

// Find はメモのうち repo と status が一致するものを返す。空の条件は絞らない。該当なしは空の配列。
func (s Store) Find(repo, status string) ([]Item, error) {
	if status != "" {
		if err := validStatus(status); err != nil {
			return nil, err
		}
	}
	items, err := s.list()
	if err != nil {
		return nil, err
	}
	return Filter(items, repo, status), nil
}

// Handed は保持期間 (ClosedRetention) の間の handed のメモを id の順に返す。該当なしは空の配列。保持期間は
// Prune と同じく mtime で見るので、daemon が止まって Prune が回らない間も期間を過ぎたメモは返さない。
func (s Store) Handed(now time.Time) ([]Item, error) {
	items := []Item{}
	if s.Dir == "" {
		return items, nil
	}
	entries, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return items, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if !isItemFile(e) || now.Sub(e.ModTime()) >= ClosedRetention {
			continue
		}
		if item, ok := s.readItem(filepath.Join(s.Dir, e.Name())); ok && item.Status == StatusHanded {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

// Filter は items のうち repo と status が一致するものを返す。空の条件は絞らない。該当なしは空の配列。
func Filter(items []Item, repo, status string) []Item {
	matched := []Item{}
	for _, item := range items {
		if (repo == "" || item.Repo == repo) && (status == "" || item.Status == status) {
			matched = append(matched, item)
		}
	}
	return matched
}

// Mentioned は items のうち text に id が書かれたメモを、書かれた順に返す。items に無い id (消えたメモ) は落とす。
// タスクの description からそのタスクが扱うメモを引くのに使い、メモの側にはタスクを書き戻さない。
func Mentioned(items []Item, text string) []Item {
	byID := map[string]Item{}
	for _, item := range items {
		byID[item.ID] = item
	}
	matched := []Item{}
	for _, id := range mentionedIDs(text) {
		if item, ok := byID[id]; ok {
			matched = append(matched, item)
		}
	}
	return matched
}

// PlacedDuring は items のうち、sessionID のセッションが taskID のタスクの途中で置いたメモを返す。
// 別のセッションが置いたメモにまとめたものも、足した source で引ける。該当なしは空の配列。
func PlacedDuring(items []Item, sessionID, taskID string) []Item {
	matched := []Item{}
	for _, item := range items {
		for _, src := range item.Sources {
			if src.SessionID == sessionID && src.TaskID == taskID {
				matched = append(matched, item)
				break
			}
		}
	}
	return matched
}

// Request は置く中身と、置いたセッションの ID。
type Request struct {
	Entry
	SessionID string
}

// validStatus は status が open / handed / discarded のどれかかを確かめる。
func validStatus(status string) error {
	switch status {
	case StatusOpen, StatusHanded, StatusDiscarded:
		return nil
	}
	return fmt.Errorf("status %q は open / handed / discarded のどれでもない", status)
}

// validDestination は status に合う宛先かを確かめる。handed には sid:<session_id>、repo:<絶対パス>、
// issue:<owner>/<repo>#<番号> のどれかが要り、それ以外の status には宛先を渡さない。
func validDestination(status, to string) error {
	if status != StatusHanded {
		if to != "" {
			return fmt.Errorf("宛先 %q は handed にするときだけ渡す", to)
		}
		return nil
	}
	if id, ok := strings.CutPrefix(to, destinationSession); ok && statefile.ValidSessionID(id) {
		return nil
	}
	if path, ok := strings.CutPrefix(to, destinationRepo); ok && filepath.IsAbs(path) {
		return nil
	}
	if DestinationIssue(to) != "" {
		return nil
	}
	return fmt.Errorf("handed の宛先 %q は sid:<session_id> / repo:<絶対パス> / issue:<owner>/<repo>#<番号> のどれでもない", to)
}

// locked は parking/ を作り、ロックを取って fn を呼ぶ。
func (s Store) locked(fn func(dir string) error) error {
	return statefile.Locked(s.FS, s.Dir, lockFile, func() error { return fn(s.Dir) })
}

// normalize は同じメモかを見るための title。空白 (全角を含む) をすべて落として小文字にする。
// 日本語の title は語の区切りに空白を使わないので、空白の有無や数の揺れを同じメモとみなす。
func normalize(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), ""))
}

// hasSource は同じ置き方 (session、task、detail の組) が既にあるか。同じ source でも detail が新しければ
// 後から分かった補足として残す。
func hasSource(sources []Source, src Source) bool {
	for _, s := range sources {
		if s.SessionID == src.SessionID && s.TaskID == src.TaskID && s.Detail == src.Detail {
			return true
		}
	}
	return false
}

// newID は置いた時刻と乱数で id を作る。時刻を先に置くので、名前の順が置いた順になる。
// 時刻は UTC にする。端末の時刻帯に左右されず、ファイル名の並びが時刻の並びと一致する。人に見せるときは
// id の時刻を出さず、sources の at を JST で出す (gui/frontend/src/memo.js の stamp)。記録に書く時刻は offset 付きの
// RFC 3339 のまま揃えない。どの offset でも同じ瞬間に戻せるので、揃えるのは表示の側だけで足りる。
func newID(at time.Time) (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("id の乱数を作れない: %w", err)
	}
	return at.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b), nil
}

// idPattern は newID が作る id の形。前後に英数字が続くものは別の文字列とみなす。
var idPattern = regexp.MustCompile(`\b\d{8}T\d{6}-[0-9a-f]{8}\b`)

// mentionedIDs は text に書かれたメモの id を、現れた順に重複なく返す。無ければ空の配列。
func mentionedIDs(text string) []string {
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range idPattern.FindAllString(text, -1) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func (s Store) write(dir string, item Item) error {
	return statefile.WriteJSONAtomic(s.FS, filepath.Join(dir, item.ID+".json"), ".item.*", item)
}

// readDir は dir のメモを id の順に返す。ロックと書きかけの一時ファイル (先頭が .) は読まない。
func (s Store) readDir(dir string) []Item {
	entries, err := afero.ReadDir(s.FS, dir)
	if err != nil {
		return nil
	}
	items := []Item{}
	for _, e := range entries {
		if !isItemFile(e) {
			continue
		}
		if item, ok := s.readItem(filepath.Join(dir, e.Name())); ok {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func isItemFile(e os.FileInfo) bool {
	name := e.Name()
	return !e.IsDir() && name[0] != '.' && filepath.Ext(name) == ".json"
}

func (s Store) readItem(path string) (Item, bool) {
	data, err := afero.ReadFile(s.FS, path)
	if err != nil {
		return Item{}, false
	}
	var item Item
	if err := json.Unmarshal(data, &item); err != nil || item.ID == "" {
		return Item{}, false
	}
	return item, true
}
