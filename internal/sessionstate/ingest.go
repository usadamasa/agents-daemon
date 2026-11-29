package sessionstate

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/usadamasa/agents-daemon/internal/ratelimit"
	"github.com/usadamasa/agents-daemon/internal/rexplace"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// statuslineInput は Claude Code が statusline コマンドの stdin に渡す JSON のうち、
// sidecar file に要る部分だけを受ける形。値は pointer で受けて null と 0 を区別する。
// 5 時間ウィンドウの切り替わりでは five_hour が {null, null} で届く (実機で観測) ため、
// この区別が無いと直前の resets_at を epoch 0 で上書きしてしまう。
type statuslineInput struct {
	SessionID string `json:"session_id"`
	// SessionName は --name か /rename で付けた名前、無ければ Claude Code が付けた題。どちらも無ければ来ない。
	// cc-premise: 2.1.310 statusline session_name は custom title、無ければ AI の題 (ListAgents の名前とは別。衝突で -dc のような接尾辞が付いた名前は来ない)
	SessionName   string `json:"session_name"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
	RateLimits *struct {
		FiveHour *statuslineWindow `json:"five_hour"`
		SevenDay *statuslineWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

// statuslineWindow は stdin 側の 1 ウィンドウ。resets_at を float64 で受けるのは、
// 実機では整数だが小数で届いても取りこぼさないため (int64 だと Unmarshal が失敗して
// rate-limits が書かれず、上限待ちの pane の起床時刻が消える)。
type statuslineWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

// IngestStatusline は statusline の stdin (input) から context/ と rate-limits/ の
// sidecar file を書く。`agents-daemon ingest-statusline` の本体で、statusline の描画
// ごとに呼ばれる。
//
//   - session_id が空なら何も書かない (判断材料が無い)
//   - context/<session_id>.json は毎回書く。block と session の対応は最新の記録を採るので、
//     書かない描画があると対応が古くなる
//   - rate-limits/<session_id>.json は resets_at が非 null のウィンドウがあるときだけ書く
//     (rateLimitWindows)。無い (初回 API レスポンス前、rate_limits が届かない契約、5 時間ウィンドウの
//     切り替わり) ときは既存ファイルを残す
//
// 端末多重化ツールの場所はプロセスの環境変数から読む (ingestStatuslineWithEnv)。
func (s Store) IngestStatusline(input []byte, now time.Time) error {
	return s.ingestStatuslineWithEnv(input, os.Getenv, now)
}

// ingestStatuslineWithEnv は IngestStatusline の本体で、環境変数を getenv から読む。
// statusline の command は Claude Code の子プロセスなので rex の場所を
// 継承しており、その場所を context/<session_id>.json の multiplexer に書く (rexplace.FromEnv)。
func (s Store) ingestStatuslineWithEnv(input []byte, getenv func(string) string, now time.Time) error {
	var in statuslineInput
	if err := json.Unmarshal(input, &in); err != nil {
		return fmt.Errorf("statusline の入力のパースに失敗: %w", err)
	}
	if in.SessionID == "" {
		return nil
	}
	// 片方だけ書いて止まらないよう、どちらかを書く前に検証する
	if !statefile.ValidSessionID(in.SessionID) {
		return fmt.Errorf("session ID %q はファイル名に使えない文字を含む", in.SessionID)
	}

	rec := sessioncontext.Record{
		SessionID:      in.SessionID,
		SessionName:    in.SessionName,
		UsedPercentage: roundPercent(in.ContextWindow.UsedPercentage),
		ObservedAt:     now,
	}
	if place, ok := rexplace.FromEnv(getenv); ok {
		rec.Multiplexer = &sessioncontext.MultiplexerRef{Kind: sessioncontext.MultiplexerKindRex, Block: place.Block}
	}
	if err := s.Context.Write(rec); err != nil {
		return err
	}

	fiveHour, sevenDay, ok := in.rateLimitWindows()
	if !ok {
		return nil
	}
	if sd := in.RateLimits.SevenDay; sd != nil && sd.window() == nil {
		// seven_day が値を持たない描画は、直前に書いた seven_day を残す。
		prev, err := s.RateLimits.Load(in.SessionID)
		if err != nil {
			return err
		}
		if prev.HasSevenDay() {
			sevenDay = &ratelimit.Window{UsedPercentage: prev.SevenDayUsed, ResetsAt: prev.SevenDayResetsAt}
		}
	}
	return s.RateLimits.Write(in.SessionID, now, fiveHour, sevenDay)
}

// rateLimitWindows は stdin の rate_limits を書き出すウィンドウへ写す。resets_at のあるウィンドウだけを返し、
// 1 つも無ければ (false) で、呼び出し元は書かない。five_hour が値を null で持つ描画 (ウィンドウの切り替わり) も
// (false) にして、直前の five_hour を seven_day だけの state で上書きしない。five_hour のキーごと無い入力は
// 5 時間ウィンドウの無いプラン (認証済みの Ultra) で、seven_day だけで書く (#338)。seven_day のキーごと無い入力も
// そのウィンドウの無いプランとして書かない。seven_day が値を null で持つ描画は、呼び出し元が直前の値を残す。
// cc-premise: 2.1.316 statusline rate_limits は five_hour と seven_day を個別に省く
func (in *statuslineInput) rateLimitWindows() (fiveHour, sevenDay *ratelimit.Window, ok bool) {
	if in.RateLimits == nil {
		return nil, nil, false
	}
	if fh := in.RateLimits.FiveHour; fh != nil && fh.window() == nil {
		return nil, nil, false
	}
	fiveHour = in.RateLimits.FiveHour.window()
	sevenDay = in.RateLimits.SevenDay.window()
	return fiveHour, sevenDay, fiveHour != nil || sevenDay != nil
}

// maxResetsAt は resets_at として受ける秒の絶対値の上限。float64 が整数を正確に持てる範囲 (2^53) に限り、
// int64 へ変換できない値や丸められた値を別の時刻として書かない。
const maxResetsAt = 1 << 53

// window は stdin 側のウィンドウを書き出す形へ写す。w が nil か、resets_at が null か時刻として読めない値なら nil。
// used_percentage だけが null の描画は実機で見ていないが、読み手 (ratelimit.Store.Load)
// は null も 0 に読むので 0 で書く。
func (w *statuslineWindow) window() *ratelimit.Window {
	if w == nil || w.ResetsAt == nil {
		return nil
	}
	v := *w.ResetsAt
	if math.IsNaN(v) || math.Abs(v) > maxResetsAt {
		return nil
	}
	return &ratelimit.Window{
		UsedPercentage: roundPercent(w.UsedPercentage),
		ResetsAt:       time.Unix(int64(v), 0),
	}
}

// roundPercent は使用率を整数へ丸める (nil は 0)。jq の round と同じ四捨五入 (0.5 は 0 から遠い側へ)。
func roundPercent(v *float64) float64 {
	if v == nil {
		return 0
	}
	return math.Round(*v)
}
