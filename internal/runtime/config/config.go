// Package config は agents-daemon の設定 (${XDG_CONFIG_HOME:-~/.config}/agents-daemon/config.json) を
// 読み込み、検証する。ファイルが存在しない場合は全項目デフォルトとして扱い、
// 個々のキーが不正な場合もそのキーだけデフォルトへ落として起動を継続する。
// 設定ファイルの typo で daemon 全体が黙って無効化される事故を避けるための方針である。
package config

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Config は agents-daemon の検証済み設定。
type Config struct {
	Enabled             bool
	PollIntervalSeconds int
	IdleShutdownMinutes int
	// ReadLines は tell が送る前に pane の画面を末尾から何行読むか。通知欄の判定は更に末尾 DetectionTailLines 行だけを見る。
	ReadLines          int
	DetectionTailLines int
	// SubmitDelayMs は tell が文面を打ってから Enter を送るまでの待ち。
	SubmitDelayMs int
}

// Default は全項目デフォルト値の Config を返す。
func Default() Config {
	return Config{
		Enabled:             true,
		PollIntervalSeconds: 5,
		IdleShutdownMinutes: 30,
		ReadLines:           25,
		DetectionTailLines:  15,
		SubmitDelayMs:       400,
	}
}

// rawConfig は設定ファイルをそのまま受ける入れ物。フィールドをポインタにしているのは
// 「キーが省略された」(nil のまま) と「キーは書かれているが値が不正」(非 nil だが
// validate で弾かれる) を区別するため。bool のように 0 値が意味を持つ型では
// 非ポインタだと「省略」と「明示的な false/0」を取り違えてしまう。
type rawConfig struct {
	Enabled             *bool `json:"enabled"`
	PollIntervalSeconds *int  `json:"pollIntervalSeconds"`
	IdleShutdownMinutes *int  `json:"idleShutdownMinutes"`
	ReadLines           *int  `json:"readLines"`
	DetectionTailLines  *int  `json:"detectionTailLines"`
	SubmitDelayMs       *int  `json:"submitDelayMs"`
}

// Load は path から設定を読み込む。
// ファイルが存在しない場合はエラーにせずデフォルト値を返す (ツールは設定ファイルが
// 無い状態でも動く必要がある)。JSON の構文が壊れている場合や個々のキーの型/値が
// 不正な場合も、そのキーだけデフォルトへ落として起動を継続する。知らないキーは無視する。
func Load(path string) (Config, error) {
	return LoadFS(statefs.OS(), path)
}

// LoadFS は fsys の path から設定を読み込む。読み方は Load と同じ。
func LoadFS(fsys statefs.FS, path string) (Config, error) {
	cfg := Default()

	data, err := readFile(fsys, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}

	// Unmarshal が型不一致のフィールドをスキップして「できる範囲まで」埋めてくれるため、
	// ここで返るエラーは無視してよい (壊れたキーは raw 側で nil のまま残り、
	// 後段の applyRaw がデフォルトへ落とす)。
	var raw rawConfig
	_ = json.Unmarshal(data, &raw)

	applyRaw(&cfg, &raw)
	return cfg, nil
}

// readFile は fsys の path の中身を返す。runtime の component は afero を import しないので、Open と ReadAll で読む。
func readFile(fsys statefs.FS, path string) ([]byte, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// 時間の設定の上限 (どれも 10 年)。使う側は単位を掛けて time.Duration (約 292 年) にするので、上限で溢れを防ぐ。
// これを超える値は書き誤りとして既定値へ落とす。
const (
	maxSettingSeconds = 10 * 365 * 24 * 3600
	maxSettingMinutes = maxSettingSeconds / 60
	maxSettingMs      = maxSettingSeconds * 1000
)

// inRange は v が指定されていて lo 以上 hi 以下かを返す。
func inRange(v *int, lo, hi int) bool {
	return v != nil && *v >= lo && *v <= hi
}

// applyRaw は raw の各キーを検証しつつ cfg へ反映する。値が不正なキーは
// 黙って既定値のままにする (タイプミス 1 つで daemon 全体が止まらないようにするため)。
func applyRaw(cfg *Config, raw *rawConfig) {
	if raw.Enabled != nil {
		cfg.Enabled = *raw.Enabled
	}
	if v := raw.PollIntervalSeconds; inRange(v, 1, maxSettingSeconds) {
		cfg.PollIntervalSeconds = *v
	}
	if v := raw.IdleShutdownMinutes; inRange(v, 1, maxSettingMinutes) {
		cfg.IdleShutdownMinutes = *v
	}
	if v := raw.ReadLines; v != nil && *v >= 5 {
		cfg.ReadLines = *v
	}
	if v := raw.DetectionTailLines; v != nil && *v >= 1 {
		cfg.DetectionTailLines = *v
	}
	// 型の違う値は 0 で届くので、0 は既定値へ落とす。
	if v := raw.SubmitDelayMs; inRange(v, 1, maxSettingMs) {
		cfg.SubmitDelayMs = *v
	}
}
