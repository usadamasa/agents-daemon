// Package statefile は XDG state 配下に別プロセスが読み書きするファイルの共通の作法を持つ。
// セッション ID をファイル名に使うときの検証、書きかけを読ませないための原子的な書き込み、
// 「無ければ正常系、壊れていればエラー」の JSON の読み込み、置き場の古いファイルを mtime で消す掃除、
// 置き場のディレクトリの読み書きを直列にする lock。
// 書いている途中に別プロセス (daemon、statusline、hook、mod) が読みうるファイルはここを通す。
package statefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// sessionIDPattern はファイル名に使ってよい session ID の形。多重化ツールや入力から受け取った
// 値をそのままパスへ結合するため、区切り文字を含む値でディレクトリの外へ
// 出られないことをここで保証する。
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidSessionID は id をファイル名に使ってよいかを返す。空、`.` と `..` (自分と親のディレクトリを指す)、
// `-` 始まり (コマンドの引数に渡すと option に読まれる) は不可。
func ValidSessionID(id string) bool {
	return sessionIDPattern.MatchString(id) && id != "." && id != ".." && id[0] != '-'
}

// SessionPath は dir 配下で sessionID に対応するファイルのパスを返す。
// 読み書き両側の規則がずれないよう、sidecar file のパスの組み立てはここだけに置く。
// sessionID が空なら ("", nil)、不正な文字を含む場合はエラーを返す。
func SessionPath(dir, sessionID, ext string) (string, error) {
	if sessionID == "" {
		return "", nil
	}
	if !ValidSessionID(sessionID) {
		return "", fmt.Errorf("session ID %q はファイル名に使えない文字を含む", sessionID)
	}
	return filepath.Join(dir, sessionID+ext), nil
}

// ReadJSON は path の JSON を v へ読む。ファイルが無ければ (false, nil) で v に触らない。
// 読めない・JSON として壊れている・型が合わない場合はエラーで、無いのとは区別する。エラーのときも v に触らない
// (json.Unmarshal は型の合わない欄の前までを書いてから失敗するので、先に v と同じ型の空の値へ読んで確かめる)。
// 壊れていても読み飛ばしたい読み手 (ディレクトリを走査して拾えるものだけ集める側) は使わない。
func ReadJSON(fsys statefs.FS, path string, v any) (bool, error) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("%s の読み込みに失敗: %w", path, err)
	}
	if t := reflect.TypeOf(v); t != nil && t.Kind() == reflect.Pointer {
		if err := json.Unmarshal(data, reflect.New(t.Elem()).Interface()); err != nil {
			return false, fmt.Errorf("%s のパースに失敗: %w", path, err)
		}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s のパースに失敗: %w", path, err)
	}
	return true, nil
}

// WriteJSONAtomic は v を JSON 1 行 (末尾に改行) にして path へ原子的に書く。
func WriteJSONAtomic(fsys statefs.FS, path, tmpPattern string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("%s の JSON 化に失敗: %w", filepath.Base(path), err)
	}
	return WriteFileAtomic(fsys, path, tmpPattern, append(data, '\n'))
}

// WriteFileAtomic は data を path へ原子的に書く。
// 一時ファイルは path と同じディレクトリに tmpPattern の名前で作る。別のファイル
// システムだと rename が原子的でなくなり、読み手が書きかけを読むため。rename 前に
// 失敗したら一時ファイルを消す。消し損ねたものを拾うのは置き場の掃除 (daemon の housekeeping、
// dreamstate の Prune) で、掃除の対象外の場所に書くなら残骸は残る。
func WriteFileAtomic(fsys statefs.FS, path, tmpPattern string, data []byte) error {
	dir := filepath.Dir(path)
	if err := fsys.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%s の作成に失敗: %w", dir, err)
	}
	tmp, err := afero.TempFile(fsys, dir, tmpPattern)
	if err != nil {
		return fmt.Errorf("一時ファイルの作成に失敗: %w", err)
	}
	if err := writeAndClose(tmp, data); err != nil {
		return errors.Join(err, fsys.Remove(tmp.Name()))
	}
	if err := fsys.Rename(tmp.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("%s への置き換えに失敗: %w", path, err), fsys.Remove(tmp.Name()))
	}
	return nil
}

// writeAndClose は f へ data を書き切って閉じる。Close の失敗も書き込みの失敗として返す。
func writeAndClose(f afero.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("一時ファイルへの書き込みに失敗: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("一時ファイルのクローズに失敗: %w", err)
	}
	return nil
}

// Locked は dir を作り、dir の lockName のファイルを排他の lock で取って fn を呼ぶ。fn が返ると lock を外す。
// 置き場のディレクトリへの読んでから書く操作を、別プロセスの間で直列にする。lock のファイルは残り、掃除は
// 置き場ごとの Prune が読み飛ばす。
func Locked(fsys statefs.FS, dir, lockName string, fn func() error) error {
	if err := fsys.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%s の作成に失敗: %w", filepath.Base(dir), err)
	}
	held, err := fsys.Lock(filepath.Join(dir, lockName), statefs.Exclusive)
	if err != nil {
		return fmt.Errorf("ロックを取れない: %w", err)
	}
	defer func() { _ = held.Unlock() }()
	return fn()
}
