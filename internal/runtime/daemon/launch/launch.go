// Package launch は daemon の process を detach 起動し、起動の排他の lock を子へ継がせる。
// tick を回すのは daemon パッケージで、こちらは起こすところまでを持つ。
package launch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
)

// Action は `daemon --ensure` が何をしたか。
type Action string

const (
	// Started は daemon を detach 起動したことを表す。
	Started Action = "started"
	// AlreadyRunning は生きている daemon が既に居たので何もしなかったことを表す。
	AlreadyRunning Action = "already_running"
	// OutsideRex は rex の外 (監視する block が無い) なので何もしなかったことを表す。
	OutsideRex Action = "outside_rex"
)

// Report は `daemon --ensure --json` が出す形。
type Report struct {
	Action Action `json:"action"`
}

// Ensure は生存している daemon が無ければこのバイナリを detach 起動する。
// SessionStart hook から呼ばれる想定なので、常に高速に戻り、hook を絶対に
// ブロック/失敗させない設計にする。
func Ensure(p apppath.Paths, dryRun bool) (Action, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("実行ファイルパスの取得に失敗: %w", err)
	}
	return ensure(p, func(lock *os.File) error { return Spawn(exe, dryRun, p, lock) })
}

// ensure は lock を試し、取れなければ既に動いているとして何もしない。取れたら lock を持ったまま spawn に渡して
// 子へ継がせ (daemonstate.HandOver)、起こした後で自分の分を離す。子は RunForeground で継いだ lock をそのまま持つ。
// 離してから子が取り直す形にすると、その間に `stop` が「daemon は居ない」で返った後で子が動き出す。
func ensure(p apppath.Paths, spawn func(lock *os.File) error) (Action, error) {
	lock, err := daemonstate.AcquireLock(daemonstate.LockFile(p))
	if err != nil {
		if errors.Is(err, daemonstate.ErrAlreadyRunning) {
			return AlreadyRunning, nil
		}
		return "", err
	}
	spawnErr := spawn(lock)
	if err := lock.Close(); err != nil && spawnErr == nil {
		return "", fmt.Errorf("lock を離せません: %w", err)
	}
	if spawnErr != nil {
		return "", spawnErr
	}
	return Started, nil
}

// Spawn は exe を `daemon --foreground` として detach 起動し、lock を子へ継がせる。
// 呼び出し元 (hook 経由の Ensure、実行ファイル更新時の入れ替え) を
// ブロックしないよう、Wait せずに切り離す。
func Spawn(exe string, dryRun bool, p apppath.Paths, lock *os.File) error {
	if err := os.MkdirAll(filepath.Dir(p.LogFile()), 0o700); err != nil {
		return fmt.Errorf("ログディレクトリの作成に失敗: %w", err)
	}
	// 子の stdout / stderr は現行ログへ向ける (panic の痕跡を残すため)。子が日付境界で
	// rotate しても、この fd は rename 後のファイルを指し続けるので追記先は失われない。
	logFile, err := os.OpenFile(p.LogFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- 固定パターンから組み立てたパス
	if err != nil {
		return fmt.Errorf("ログファイルを開けません: %w", err)
	}
	defer func() { _ = logFile.Close() }()

	args := []string{"daemon", "--foreground"}
	if dryRun {
		// detach 起動でも dry-run を引き継ぐ。引き継がないと --ensure --dry-run が
		// 実際には送信する daemon を生む、という最も危険な取り違えになる。
		args = append(args, "--dry-run")
	}
	cmd := exec.Command(exe, args...) // #nosec G204 -- 自分自身の実行ファイルパスのみを起動する
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	daemonstate.HandOver(cmd, lock)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("daemon の起動に失敗: %w", err)
	}
	// Wait しない (detach させるため)。Release は Wait を呼ばない場合の後始末。
	return cmd.Process.Release()
}
