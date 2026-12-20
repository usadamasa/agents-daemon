package sessionstate

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/usadamasa/agents-daemon/internal/rexplace"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// statuslineInput は Claude Code が statusline コマンドの stdin に渡す JSON のうち、
// sidecar file に要る部分だけを受ける形。
type statuslineInput struct {
	SessionID string `json:"session_id"`
	// SessionName は --name か /rename で付けた名前、無ければ Claude Code が付けた題。どちらも無ければ来ない。
	// cc-premise: 2.1.310 statusline session_name は custom title、無ければ AI の題 (ListAgents の名前とは別。衝突で -dc のような接尾辞が付いた名前は来ない)
	SessionName   string `json:"session_name"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
}

// IngestStatusline は statusline の stdin (input) から context/<session_id>.json を書く。
// `agents-daemon ingest-statusline` の本体で、statusline の描画ごとに呼ばれる。
//
//   - session_id が空なら何も書かない (判断材料が無い)
//   - それ以外は毎回書く。block と session の対応は最新の記録を採るので、書かない描画があると対応が古くなる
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
	return s.Context.Write(rec)
}

// roundPercent は使用率を整数へ丸める (nil は 0)。jq の round と同じ四捨五入 (0.5 は 0 から遠い側へ)。
func roundPercent(v *float64) float64 {
	if v == nil {
		return 0
	}
	return math.Round(*v)
}
