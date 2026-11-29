// Package apppath は daemon / CLI が触るランタイムファイルの絶対パスを解決する。
//
// 設定とランタイム状態で置き場所を分ける。どちらも XDG Base Directory に従い、
// ハーネスが管理する ~/.claude/ には置かない。設定 (config.json) は利用者が書く
// ものなので config ($XDG_CONFIG_HOME、無ければ ~/.config) 配下に置く。daemon が
// 書くランタイム状態 (PID / status / logs / rate-limits) は揮発物なので state
// ($XDG_STATE_HOME、無ければ ~/.local/state) 配下に置く。
package apppath

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// appName は XDG config / state 配下でこのツールが占めるディレクトリ名。
const appName = "agents-daemon"

// Paths は XDG config / state の起点から設定とランタイムファイルの絶対パスを解決する。
// 起点を明示的に受け取ることで、テストは $HOME / $XDG_* 相当を
// 一時ディレクトリへ差し替えられる (実行時は FromEnv が環境から埋める)。
type Paths struct {
	configDir string
	stateDir  string
}

// New は home と xdgStateHome ($XDG_STATE_HOME の値。空なら ~/.local/state)、
// xdgConfigHome ($XDG_CONFIG_HOME の値。空なら ~/.config) を起点にした Paths を作る。
// 空白だけの値と相対パスは、XDG Base Directory の仕様に合わせて未設定として扱う。
// home は絶対パスを渡す (FromEnv が確かめる)。
func New(home, xdgStateHome, xdgConfigHome string) Paths {
	return Paths{
		configDir: filepath.Join(xdgBase(xdgConfigHome, home, ".config"), appName),
		stateDir:  filepath.Join(xdgBase(xdgStateHome, home, ".local", "state"), appName),
	}
}

// usableXDG は XDG 変数の値を起点として使えるかを返す。空白だけの値と相対パスは使えない。前後の空白は落とさず
// そのまま起点にする (hooks/lib/daemon-bin.sh と hooks/daemon-bin.ts、gui/service.go と同じ規則)。
func usableXDG(value string) bool {
	return strings.TrimSpace(value) != "" && filepath.IsAbs(value)
}

// xdgBase は XDG 変数の値が使えなければ home 配下の既定値を返す。
func xdgBase(value, home string, fallback ...string) string {
	if usableXDG(value) {
		return value
	}
	return filepath.Join(append([]string{home}, fallback...)...)
}

// homeDir は $HOME を返す。空か相対パスなら置き場を決められないので失敗にする。
func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("ホームディレクトリの取得に失敗: %w", err)
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("ホームディレクトリの取得に失敗: $HOME が絶対パスでない (%q)", home)
	}
	return home, nil
}

// FromEnv は $HOME と $XDG_STATE_HOME / $XDG_CONFIG_HOME から Paths を作る。どちらかの XDG 変数が使えず、
// $HOME も使えないときは失敗にする (相対パスを返さない)。
func FromEnv() (Paths, error) {
	state, config := os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_CONFIG_HOME")
	home := ""
	if !usableXDG(state) || !usableXDG(config) {
		h, err := homeDir()
		if err != nil {
			return Paths{}, err
		}
		home = h
	}
	return New(home, state, config), nil
}

// ClaudeConfigDir は Claude Code の設定ディレクトリ。$CLAUDE_CONFIG_DIR があればそれ、無ければ ~/.claude。
// daemon はここを読むだけで、書かない。
func ClaudeConfigDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// ConfigFile は設定ファイル (<XDG config>/agents-daemon/config.json) のパス。
// 無くてもよく、その場合は既定値で動く (config.Load)。
func (p Paths) ConfigFile() string {
	return filepath.Join(p.configDir, "config.json")
}

// StateDir はランタイム状態 (PID / status / rate-limits / logs) を置くディレクトリ。
// 構成管理の対象外で、daemon が必要に応じて作成する。
func (p Paths) StateDir() string {
	return p.stateDir
}

// 別プロセスと共有する sidecar file (rate-limits / context) の
// ディレクトリとファイル名は ratelimit と sessioncontext が StateDir から導出する。
// 読み込み側と同じ場所に置いて、書き出し先の規則が二重にならないようにするため。
// cost/ (spend) と dream/ (dream) も同じく、書き手のパッケージが StateDir から導出する。

// PIDFile は稼働中 daemon の PID を保持するファイルのパス。起動の排他 (daemon.lock) を取った daemon が書く。
// daemon.lock のパスは読み書きする daemon が StateDir から導出する。
func (p Paths) PIDFile() string {
	return filepath.Join(p.StateDir(), "daemon.pid")
}

// StatusFile は daemon が毎 tick 書き出す状態スナップショットのパス。
func (p Paths) StatusFile() string {
	return filepath.Join(p.StateDir(), "status.json")
}

// LogFile は現行ログのパス (logs/daemon.log)。名前は固定で、日付が変わると applog が
// このパスに旧日付を後置した名前 (daemon.log.YYYY-MM-DD) へ同じディレクトリ内で退避する。
// ディレクトリだけが要る側は filepath.Dir で取る (LogFile と別に公開するほどの意味が無い)。
func (p Paths) LogFile() string {
	return filepath.Join(p.StateDir(), "logs", "daemon.log")
}
