package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeTestFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("テストファイルの書き込みに失敗: %v", err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Run("ファイルが存在しない場合は全項目デフォルトを返す", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "does-not-exist.json")
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(cfg, Default()) {
			t.Errorf("got %+v, want default %+v", cfg, Default())
		}
	})

	t.Run("空オブジェクトは全項目デフォルトを返す", func(t *testing.T) {
		path := writeTestFile(t, `{}`)
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(cfg, Default()) {
			t.Errorf("got %+v, want default %+v", cfg, Default())
		}
	})

	t.Run("JSON の構文が壊れている場合は全項目デフォルトを返す", func(t *testing.T) {
		path := writeTestFile(t, `{invalid`)
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(cfg, Default()) {
			t.Errorf("got %+v, want default %+v", cfg, Default())
		}
	})

	t.Run("有効な値は反映される", func(t *testing.T) {
		path := writeTestFile(t, `{
			"enabled": false,
			"pollIntervalSeconds": 10,
			"idleShutdownMinutes": 15,
			"readLines": 40,
			"detectionTailLines": 20,
			"submitDelayMs": 200
		}`)
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := Config{
			Enabled:             false,
			PollIntervalSeconds: 10,
			IdleShutdownMinutes: 15,
			ReadLines:           40,
			DetectionTailLines:  20,
			SubmitDelayMs:       200,
		}
		if !reflect.DeepEqual(cfg, want) {
			t.Errorf("got %+v, want %+v", cfg, want)
		}
	})

	t.Run("知らないキーは無視され、他のキーはそのまま効く", func(t *testing.T) {
		// 知らないキー (前のバージョンで消した設定を含む) で起動が止まったり他のキーが落ちたりしない。
		path := writeTestFile(t, `{"unknownKey": true, "otherUnknown": {"x": 1}, "marginSeconds": 45, "retryMessage": "go on", "pollIntervalSeconds": 45}`)
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := Default()
		want.PollIntervalSeconds = 45
		if !reflect.DeepEqual(cfg, want) {
			t.Errorf("got %+v, want %+v", cfg, want)
		}
	})

	t.Run("不正な単一キーはそのキーだけデフォルトへ落ちる", func(t *testing.T) {
		path := writeTestFile(t, `{
			"pollIntervalSeconds": 0,
			"idleShutdownMinutes": 45,
			"submitDelayMs": "not-a-number",
			"readLines": 2,
			"detectionTailLines": 0
		}`)
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := Default()
		want.IdleShutdownMinutes = 45
		if !reflect.DeepEqual(cfg, want) {
			t.Errorf("got %+v, want %+v (valid key must survive neighboring bad keys)", cfg, want)
		}
	})
}
