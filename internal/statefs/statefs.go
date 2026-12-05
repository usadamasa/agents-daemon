// Package statefs は state のファイル操作の差し込み口。ファイルの読み書きは afero.Fs に任せ、afero が持たない
// プロセス間の lock と OS の拡張 (hard link、同一ファイルの判定、ctime) を足す。本番は OS、テストは statefsmem を渡す。
package statefs

import (
	"errors"
	"os"
	"time"

	"github.com/spf13/afero"
)

// FS は state のファイル操作。
type FS interface {
	afero.Fs
	Locker
	Ext
}

// Mode は lock の種類。
type Mode int

const (
	// Shared はほかの Shared と同時に持てる lock。
	Shared Mode = iota
	// Exclusive はほかのどの lock とも同時に持てない lock。
	Exclusive
)

// ErrLocked は TryLock の対象をほかの持ち主が持っていることを表す。
var ErrLocked = errors.New("lock をほかの持ち主が持っている")

// Locker は path を対象にした lock。path がディレクトリならそれ自体、無ければ空のファイルを作って対象にする。
type Locker interface {
	// Lock は path の lock を mode で取れるまで待つ。
	Lock(path string, mode Mode) (Held, error)
	// TryLock は path の Exclusive の lock を待たずに取る。ほかの持ち主が持っていれば ErrLocked。
	TryLock(path string) (Held, error)
}

// Held は持っている lock。
type Held interface {
	Unlock() error
}

// Ext は afero.Fs に無い OS の操作。
type Ext interface {
	// Link は oldname の hard link を newname に作る。newname が既にあれば os.ErrExist。
	Link(oldname, newname string) error
	// SameFile は a と b が同じファイルを指すかを返す。
	SameFile(a, b os.FileInfo) bool
	// ChangeTime は info のファイルの状態が最後に変わった時刻 (ctime) を返す。
	ChangeTime(info os.FileInfo) time.Time
}
