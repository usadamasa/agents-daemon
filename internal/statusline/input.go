// Package statusline は Claude Code の statusline コマンドの描画を持つ。
// stdin の JSON の取り出し (input)、幅モード (mode)、描画 (view.render) に
// 分かれる。state の書き込み (sessionstate)、cost の台帳 (spend)、git の参照 (resolve.go) を
// 組み立てて view に渡すのは Run (run.go) で、cmd は環境とパスを渡すだけにする。rex のタブの名前は
// daemon の status.json から読み (resolve.go)、statusline から rex には問い合わせない。
package statusline

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"
)

// input は statusline の stdin から描画に要る値を取り出したもの。
type input struct {
	Model       string
	CurrentDir  string
	ProjectDir  string
	Worktree    string
	OutputStyle string
	Version     string
	// Effort はセッションの effort level。model が effort に対応しなければ空で、項目を出さない。
	// cc-premise: 2.1.330 statusline effort.level はセッションの値 (subagent・skill の値ではない)。--effort と CLAUDE_CODE_EFFORT_LEVEL も反映する
	Effort string
	// Cost はセッションの累計 (USD)。
	Cost float64
	// ContextTokens と ContextPercent は Claude Code がモデルごとの実効上限を踏まえて
	// 算出済みの値。こちらで再計算しない。
	ContextTokens  int64
	ContextPercent int
	SessionID      string
	// SessionName は /rename・--name の名前か、AI が付けた題。どちらも無ければ空で、項目を出さない。
	// cc-premise: 2.1.336 statusline session_name は custom name か AI の題で、既定の表示名 (my-app-3f) は入らず、無ければ key ごと無い
	SessionName string
	// 利用上限は「無い」を nil で表す (非サブスク契約では 3 つとも nil)。
	FiveHourPercent  *int
	FiveHourResetsAt *time.Time
	SevenDayPercent  *int
}

// rawInput は stdin の JSON のうち描画に要る部分。null と 0 を区別するものは pointer で受ける。
type rawInput struct {
	Model struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Workspace struct {
		CurrentDir  string `json:"current_dir"`
		ProjectDir  string `json:"project_dir"`
		GitWorktree string `json:"git_worktree"`
	} `json:"workspace"`
	Cwd         string `json:"cwd"`
	OutputStyle struct {
		Name string `json:"name"`
	} `json:"output_style"`
	Version string `json:"version"`
	Effort  struct {
		Level string `json:"level"`
	} `json:"effort"`
	Cost struct {
		TotalCostUSD float64 `json:"total_cost_usd"`
	} `json:"cost"`
	ContextWindow struct {
		TotalInputTokens float64 `json:"total_input_tokens"`
		UsedPercentage   float64 `json:"used_percentage"`
	} `json:"context_window"`
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name"`
	RateLimits  struct {
		FiveHour rawWindow `json:"five_hour"`
		SevenDay rawWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

type rawWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

// parseInput は stdin の JSON を input にする。無い値は statusline.sh の既定 (model は "?"、
// current_dir が無ければ cwd、数値は 0) に揃える。
func parseInput(data []byte) (input, error) {
	var raw rawInput
	if err := json.Unmarshal(data, &raw); err != nil {
		return input{}, fmt.Errorf("statusline の入力のパースに失敗: %w", err)
	}
	in := input{
		Model:          raw.Model.DisplayName,
		CurrentDir:     raw.Workspace.CurrentDir,
		ProjectDir:     raw.Workspace.ProjectDir,
		Worktree:       raw.Workspace.GitWorktree,
		OutputStyle:    raw.OutputStyle.Name,
		Version:        raw.Version,
		Effort:         raw.Effort.Level,
		Cost:           raw.Cost.TotalCostUSD,
		ContextTokens:  int64(raw.ContextWindow.TotalInputTokens),
		ContextPercent: usagePercent(raw.ContextWindow.UsedPercentage),
		SessionID:      raw.SessionID,
		SessionName:    raw.SessionName,
	}
	if in.Model == "" {
		in.Model = "?"
	}
	if in.CurrentDir == "" {
		in.CurrentDir = raw.Cwd
	}
	if p := raw.RateLimits.FiveHour.UsedPercentage; p != nil {
		in.FiveHourPercent = new(usagePercent(*p))
	}
	if at := raw.RateLimits.FiveHour.ResetsAt; at != nil {
		in.FiveHourResetsAt = new(time.Unix(int64(*at), 0))
	}
	if p := raw.RateLimits.SevenDay.UsedPercentage; p != nil {
		in.SevenDayPercent = new(usagePercent(*p))
	}
	return in, nil
}

// roundPercent は jq の round と同じ四捨五入 (0.5 は 0 から遠い側へ)。
func roundPercent(v float64) int {
	return int(math.Round(v))
}

// usagePercent は stdin の使用率を 0 から 100 に収めてから丸める。範囲の外の値は描画に出さない。
func usagePercent(v float64) int {
	return roundPercent(min(max(v, 0), 100))
}

// cc-premise: 2.1.310 statusline 実行前に COLUMNS が設定される
//
// mode は表示幅による段階的な圧縮。Claude Code v2.1.153+ は statusline の実行前に COLUMNS へ
// 端末の実サイズを入れる。多重化ツールで pane を分割すると幅が縮み、3 行構成のままでは
// 折り返して行数を食うため、幅に応じて出力量を落とす。
type mode int

const (
	// ModeFull は 3 行構成。
	ModeFull mode = iota
	// ModeCompact は 1 行に畳む (100 桁未満)。
	ModeCompact
	// ModeHidden は何も出さない (60 桁未満)。
	ModeHidden
)

const (
	compactColumns = 100
	hiddenColumns  = 60
)

// columns は COLUMNS の値を桁数として読む。読めないか 0 以下なら 0 (幅が分からない)。
func columns(value string) int {
	cols, err := strconv.Atoi(value)
	if err != nil || cols <= 0 {
		return 0
	}
	return cols
}

// modeFor は COLUMNS の値からモードを決める。取れない環境 (古い版、他ハーネス) では
// 0 や非数値になり、従来どおり full にする。
func modeFor(value string) mode {
	cols := columns(value)
	if cols == 0 {
		return ModeFull
	}
	switch {
	case cols < hiddenColumns:
		return ModeHidden
	case cols < compactColumns:
		return ModeCompact
	default:
		return ModeFull
	}
}
