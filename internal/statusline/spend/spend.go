// Package spend は statusline が記録するセッションごとの cost の台帳。
//
// 利用上限が API から届かない契約 (Enterprise の seat) では rate_limits が statusline の stdin に
// 来ないため、cost をセッション横断で合算して自分で出す。出すのはその日の消費と、当月の消費
// (シートの月額上限に対する割合)。
//
// 置き場は `${XDG_STATE_HOME:-~/.local/state}/agents-daemon/cost/<YYYY-MM-DD>/<session_id>.json`。
// 日付で入れ子になり、保持期間を日付の名前で判定するので、session_id 単位の flat な sidecar を
// mtime で消す sessionstate とは形が違う。daemon はこの台帳を読まない。書くのも消すのも statusline。
//
// 1 セッション 1 ファイルなので pane 間で競合しない。cost.total_cost_usd はセッションの累計
// なので、日付を跨いだセッション (夜通しの pane、--continue) では前日までに計上した分
// (carried_usd) を引かないとその日の消費を過大に出す。繰り越しはその日の最初の書き込みで
// 同じ session_id のほかの日の記録から決め、合算側は total - carried を足す。決め方は Record の doc。
// 累計が減らない限り、全日 (保持期間で消した日を含む) の spent の合計は最後に書いた累計に一致する。
// 累計が前より小さくなっても (session ID の再利用など) spent を負にしない。
//
// 日付は now のローカル時刻の日付。UTC で切ると日本時間の午前 9 時前が前日に入る。
// 月の区切りは実際のリセット (毎月 1 日 00:00 UTC) に対して 9 時間ずれるが、この合算は claude.ai と
// connectors の消費を含まない過小評価なので、厳密に合わせても精度は上がらない。
package spend

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

const (
	dayLayout = "2006-01-02"
	// retention は記録を残す期間。当月の集計と繰り越しに過去の記録が要るため、1 か月より長く取る。
	retention = 45 * 24 * time.Hour
)

// Ledger は台帳のディレクトリ (cost/)。ゼロ値 (Dir が空) は何も書かず、合算はゼロを返す。
type Ledger struct {
	FS  statefs.FS
	Dir string
}

// NewFS は fsys の上の XDG state ディレクトリ (apppath.Paths.StateDir) から台帳の置き場を導出する。
func NewFS(fsys statefs.FS, stateDir string) Ledger {
	return Ledger{FS: fsys, Dir: filepath.Join(stateDir, "cost")}
}

// record は <YYYY-MM-DD>/<session_id>.json の生の形。
type record struct {
	SessionID  string  `json:"session_id"`
	TotalUSD   float64 `json:"total_cost_usd"`
	CarriedUSD float64 `json:"carried_usd"`
}

// spent はその日に計上する額 (累計から前日までの繰り越しを引いたもの)。
func (r record) spent() float64 {
	return r.TotalUSD - r.CarriedUSD
}

// Spend は合算結果 (USD)。
type Spend struct {
	// Day は now と同じ日の全セッションの消費。
	Day float64
	// Month は now と同じ月の全セッションの消費。
	Month float64
}

// Record は sessionID の累計 cost (totalUSD) を now の日付の記録へ書く。statusline の描画ごとに呼ばれる。
//
//   - sessionID が空なら何も書かない
//   - その日の最初の書き込みでは、ほかの日の記録の累計の最大 (保持期間の内に記録があればその中の最大) を
//     これまでに計上した額として繰り越しにしてから、保持期間を過ぎた日を消す
//   - 2 回目以降は累計が前回と同じなら書き直さない (毎描画で書かないため)。変わっていれば、繰り越しを
//     前回の値とほかの日の spent の合計の大きい方にして書き直す (時計が戻ってほかの日に書いた分を引く。
//     保持期間で消した日の分は前回の値に残る)
//   - 繰り越しは 0 から累計の間に収め、spent を負にしない
func (l Ledger) Record(sessionID string, totalUSD float64, now time.Time) error {
	if l.Dir == "" || sessionID == "" {
		return nil
	}
	if !statefile.ValidSessionID(sessionID) {
		return fmt.Errorf("session ID %q はファイル名に使えない文字を含む", sessionID)
	}
	day := now.Format(dayLayout)
	path := filepath.Join(l.Dir, day, sessionID+".json")

	rec := record{SessionID: sessionID, TotalUSD: totalUSD}
	prev, ok := l.readRecord(path)
	if ok && prev.TotalUSD == totalUSD {
		return nil
	}
	others, err := l.otherRecords(sessionID, day)
	if err != nil {
		return err
	}
	var carried float64
	if ok {
		var spent float64
		for _, o := range others {
			spent += o.rec.spent()
		}
		carried = max(prev.CarriedUSD, spent)
	} else {
		carried = previousTotal(others, now.Add(-retention).Format(dayLayout))
		if err := l.prune(now); err != nil {
			return err
		}
	}
	rec.CarriedUSD = clampCarried(carried, totalUSD)
	return statefile.WriteJSONAtomic(l.FS, path, ".cost.*", rec)
}

// previousTotal はほかの日の記録からこれまでに計上した額を見積もる。累計は減らないので、最も大きい累計が
// 最後に書いた記録のもの。保持期間の内 (cutoff 以後) の記録があれば、その中だけで決める (累計が減った古い
// 記録を混ぜない)。
func previousTotal(others []dayRecord, cutoff string) float64 {
	var all, kept float64
	keptAny := false
	for _, o := range others {
		all = max(all, o.rec.TotalUSD)
		if o.day >= cutoff {
			kept = max(kept, o.rec.TotalUSD)
			keptAny = true
		}
	}
	if keptAny {
		return kept
	}
	return all
}

// clampCarried は繰り越しを 0 から total の間に収め、spent を負にしない。total が負なら spent を 0 にする。
func clampCarried(carried, total float64) float64 {
	return max(min(carried, total), min(total, 0))
}

// dayRecord は 1 日分の記録と、その日付。
type dayRecord struct {
	day string
	rec record
}

// otherRecords は day 以外の日にある sessionID の記録を返す。
func (l Ledger) otherRecords(sessionID, day string) ([]dayRecord, error) {
	days, err := l.days()
	if err != nil {
		return nil, err
	}
	var out []dayRecord
	for _, d := range days {
		if d == day {
			continue
		}
		if r, ok := l.readRecord(filepath.Join(l.Dir, d, sessionID+".json")); ok {
			out = append(out, dayRecord{day: d, rec: r})
		}
	}
	return out, nil
}

// Sum は now と同じ日と同じ月の全セッションの消費を合算する。
// 壊れたファイルと日付でない名前のエントリは読み飛ばす。記録が無ければゼロ値。
func (l Ledger) Sum(now time.Time) (Spend, error) {
	var spend Spend
	days, err := l.days()
	if err != nil {
		return spend, err
	}
	day := now.Format(dayLayout)
	month := now.Format("2006-01") + "-"
	for _, d := range days {
		if !strings.HasPrefix(d, month) {
			continue
		}
		v, err := l.sumDay(filepath.Join(l.Dir, d))
		if err != nil {
			return spend, err
		}
		spend.Month += v
		if d == day {
			spend.Day += v
		}
	}
	return spend, nil
}

// sumDay は 1 日分のディレクトリにある全セッションの spent を足す。
func (l Ledger) sumDay(dir string) (float64, error) {
	entries, err := afero.ReadDir(l.FS, dir)
	if err != nil {
		return 0, fmt.Errorf("%s の走査に失敗: %w", dir, err)
	}
	var sum float64
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if r, ok := l.readRecord(filepath.Join(dir, entry.Name())); ok {
			sum += r.spent()
		}
	}
	return sum, nil
}

// days は台帳直下の日付名のディレクトリを名前順で返す。ディレクトリが無い、またはゼロ値なら空。
func (l Ledger) days() ([]string, error) {
	if l.Dir == "" {
		return nil, nil
	}
	entries, err := afero.ReadDir(l.FS, l.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cost ディレクトリの走査に失敗: %w", err)
	}
	var days []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := time.Parse(dayLayout, entry.Name()); err != nil {
			continue
		}
		days = append(days, entry.Name())
	}
	return days, nil
}

// prune は保持期間を過ぎた日のディレクトリを丸ごと消す。
// 日付はディレクトリ名で比べる (mtime は当日の書き込みで更新されるので使えない)。
func (l Ledger) prune(now time.Time) error {
	days, err := l.days()
	if err != nil {
		return err
	}
	cutoff := now.Add(-retention).Format(dayLayout)
	for _, d := range days {
		if d >= cutoff {
			continue
		}
		if err := l.FS.RemoveAll(filepath.Join(l.Dir, d)); err != nil {
			return fmt.Errorf("%s の削除に失敗: %w", d, err)
		}
	}
	return nil
}

// readRecord は記録を読む。無い・壊れているなら false。
func (l Ledger) readRecord(path string) (record, bool) {
	data, err := afero.ReadFile(l.FS, path)
	if err != nil {
		return record{}, false
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, false
	}
	return r, true
}
