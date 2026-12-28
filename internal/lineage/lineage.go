// Package lineage は、どのセッションがどのセッションを起こしたか・どのセッションへ渡したかの組 (系譜) を XDG state
// 配下に置く (#865)。書くのは `spawn` と `park hand` のコマンドで、渡した側のセッションが渡した先をたどる
// (`handoffs`) のに使う。
//
//	lineage/<id>.json   組 1 つ (起こした側、起こされた側、経路、メモの id、書いた時刻)
//
// 依存の辺 (edge) とは別の記録にする。辺は「before が済まないと after を始められない」を表し、起こした操作からは
// 待ちの有無も向きも読み取れない (#172)。この記録は依存図の辺にならない。
//
// id は親と子の組から決めるので、同じ組の書き直しは 1 つにまとまる。生きているセッションへ渡したとき (park hand の
// tell) も書くので、1 つの子が複数の親を持ちうるし、渡し返せば循環する。たどる側 (Descendants) は循環で止まる。
// 起こした側のセッションが無いとき (依存図のアプリから人が起こした) は親を空にして書く。
package lineage

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Retention は子が台帳 (ledger) から消えた後も組を残さないための下限。消すのは daemon の housekeeping (Prune) で、
// 書いてからこの期間を過ぎ、子が台帳に無い組を消す。台帳は見えなくなったセッションを同じ 7 日残すので、組は
// 子を台帳から引ける間は残り、起こしたのに一度も現れなかった子の組は 7 日で消える。
const Retention = 7 * 24 * time.Hour

// 経路 (Record.Via)。
const (
	// ViaSpawn は spawn が新しいセッションとして起こした。
	ViaSpawn = "spawn"
	// ViaFork は spawn が元の会話を写して起こした (セッションの再起動)。親は写した元のセッションを起こした側。
	ViaFork = "fork"
	// ViaHand は park hand がメモを渡した。新しく起こした先と、生きていた先の両方。
	ViaHand = "hand"
)

// Record は起こした側 (Parent) と起こされた側・渡された側 (Child) の組。
type Record struct {
	// Parent は操作したセッションの ID。セッションの外 (依存図のアプリ) からの操作なら空。
	Parent string `json:"parent,omitempty"`
	Child  string `json:"child"`
	Via    string `json:"via"`
	// Memo は park hand が渡したメモの id。
	Memo      string    `json:"memo,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Store は lineage/ の置き場所を持つ。ゼロ値は Dir が空で、書き込みはエラー、読み込みは空になる。
type Store struct {
	FS  statefs.FS
	Dir string
}

// New は XDG state ディレクトリ (apppath.Paths.StateDir) から置き場所を導出する。
func New(stateDir string) Store {
	return NewFS(statefs.OS(), stateDir)
}

// NewFS は fsys の上の stateDir から置き場所を導出する。
func NewFS(fsys statefs.FS, stateDir string) Store {
	return Store{FS: fsys, Dir: filepath.Join(stateDir, "lineage")}
}

// Put は組を書く。CreatedAt は now にする。同じ親と子の組は書き直す。
func (s Store) Put(rec Record, now time.Time) error {
	if s.Dir == "" {
		return errors.New("lineage の置き場所が無い")
	}
	if err := valid(rec); err != nil {
		return err
	}
	rec.CreatedAt = now
	return statefile.WriteJSONAtomic(s.FS, s.path(rec.Parent, rec.Child), ".lineage.*", rec)
}

// valid は書いてよい組かを確かめる。
func valid(rec Record) error {
	switch {
	case !statefile.ValidSessionID(rec.Child):
		return fmt.Errorf("起こされた側の session ID %q が ID の形でない", rec.Child)
	case rec.Parent != "" && !statefile.ValidSessionID(rec.Parent):
		return fmt.Errorf("起こした側の session ID %q が ID の形でない", rec.Parent)
	case rec.Parent == rec.Child:
		return fmt.Errorf("起こした側と起こされた側が同じセッション (%s)", rec.Child)
	case rec.Via != ViaSpawn && rec.Via != ViaFork && rec.Via != ViaHand:
		return fmt.Errorf("経路 %q は spawn / fork / hand のどれでもない", rec.Via)
	}
	return nil
}

// List は組を書いた時刻の順 (同じ時刻なら子、親の順) に返す。置き場が無ければ空。壊れたファイルと書きかけの
// 一時ファイルは読み飛ばす。
func (s Store) List() ([]Record, error) {
	files, err := s.files()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(files))
	for _, f := range files {
		if f.ok {
			out = append(out, f.rec)
		}
	}
	slices.SortFunc(out, written)
	return out, nil
}

// written は組を書いた時刻の順 (同じ時刻なら子、親の順) に並べる。
func written(a, b Record) int {
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Child, b.Child), cmp.Compare(a.Parent, b.Parent))
}

// Prune は Retention より古いファイルのうち、子が台帳にある (known が true を返す) 組のほかを消し、消した数を返す。
// 読めないファイルと消し損ねた一時ファイルも古ければ消す。同じ組を書き直す Put とは直列にしない。古い組の子は
// 台帳から消えた終了済みのセッションで、そこへもう一度渡す操作は起きないため。
func (s Store) Prune(now time.Time, known func(child string) bool) (int, error) {
	files, err := s.files()
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	for _, f := range files {
		if now.Sub(f.modTime) < Retention || (f.ok && known(f.rec.Child)) {
			continue
		}
		if err := s.FS.Remove(f.path); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// file は置き場のファイル 1 つ。ok は組として読めたか。
type file struct {
	path    string
	modTime time.Time
	rec     Record
	ok      bool
}

// files は置き場の直下のファイルを返す。置き場が無ければ空。
func (s Store) files() ([]file, error) {
	if s.Dir == "" {
		return nil, nil
	}
	entries, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []file
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		f := file{path: filepath.Join(s.Dir, e.Name()), modTime: e.ModTime()}
		if e.Name()[0] != '.' && filepath.Ext(e.Name()) == ".json" {
			f.rec, f.ok = s.read(f.path)
		}
		out = append(out, f)
	}
	return out, nil
}

func (s Store) path(parent, child string) string {
	sum := sha256.Sum256([]byte(parent + "\x00" + child))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:8])+".json")
}

func (s Store) read(path string) (Record, bool) {
	data, err := afero.ReadFile(s.FS, path)
	if err != nil {
		return Record{}, false
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil || valid(rec) != nil {
		return Record{}, false
	}
	return rec, true
}

// Descent は root からたどり着いた組と、root からの段数 (直に渡した先が 1)。
type Descent struct {
	Record
	Depth int
	// Returned は、この先 (Child) から root へ渡した組があるか。渡した作業が巡って root へ戻ってきた印になる。
	Returned bool
}

// Descendants は root が起こした・渡した先を、その先が起こした先まで含めて返す。並びは浅い順で、同じ深さなら
// 書いた順。どのセッションも最初にたどり着いた組で 1 回だけ載せ、root 自身は載せない。渡し返しで組が循環していても
// 止まる。
func Descendants(recs []Record, root string) []Descent {
	recs = slices.SortedFunc(slices.Values(recs), written)
	seen := map[string]bool{root: true}
	returned := map[string]bool{}
	for _, rec := range recs {
		if rec.Child == root {
			returned[rec.Parent] = true
		}
	}
	var out []Descent
	level := []string{root}
	for depth := 1; len(level) > 0; depth++ {
		var next []string
		for _, rec := range recs {
			if rec.Parent == "" || seen[rec.Child] || !slices.Contains(level, rec.Parent) {
				continue
			}
			seen[rec.Child] = true
			out = append(out, Descent{Record: rec, Depth: depth, Returned: returned[rec.Child]})
			next = append(next, rec.Child)
		}
		level = next
	}
	return out
}
