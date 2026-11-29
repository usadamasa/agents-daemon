package daemonstate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/usadamasa/agents-daemon/internal/apppath"
)

// ErrAlreadyRunning は生存している daemon が既に存在する (lock を他の process が持っている) ことを表す。
var ErrAlreadyRunning = errors.New("daemon は既に起動しています")

// LockFile は起動の排他に使う flock の対象 ($STATE/daemon.lock)。中身は空で、読み書きするのはこのパッケージだけ
// なので apppath には置かない。
func LockFile(p apppath.Paths) string {
	return filepath.Join(p.StateDir(), "daemon.lock")
}

// AcquireLock は path を flock(LOCK_EX|LOCK_NB) で取り、開いたままの file を返す。lock は file を Close するか
// process が終わるまで続くので、呼び出し元は daemon の寿命の間 file を手放さない (到達不能になると finalizer が
// Close して lock が外れる)。他の process が持っていれば ErrAlreadyRunning。
//
// pid file を読んで生存を見る判定は「見る」と「起こす」の間に穴があり、daemon が 2 つ起きた (#227)。
// OS の排他なら取れた 1 つだけが進み、持ち主が死ねば OS が解放するので stale も残らない。
func AcquireLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("lock のディレクトリの作成に失敗: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- 固定パターンから組み立てたパス
	if err != nil {
		return nil, fmt.Errorf("lock file を開けません: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("lock を取れません: %w", err)
	}
	return f, nil
}

// lockFDEnv は親が子へ渡した lock の fd の番号を伝える環境変数。daemon の起動 (`--ensure`、実行ファイルの入れ替わり)
// だけが使う内部の取り決めで、利用者の設定ではない。
const lockFDEnv = "AGENTS_DAEMON_LOCK_FD"

// HandOver は持っている lock を cmd で起こす子へ継がせる。子は AcquireOrInheritLock で同じ lock をそのまま持つ。
// flock は開いた file を共有する process のどれかが持つ間は外れないので、親が lock を Close して終わっても、子が
// 持ち続ける。親が離してから子が取り直す間に、別の起動や `stop` が「daemon が居ない」と読む窓を作らない。
// cmd.Env が nil なら親の環境を写してから足す。
func HandOver(cmd *exec.Cmd, lock *os.File) {
	cmd.ExtraFiles = append(cmd.ExtraFiles, lock)
	fd := 3 + len(cmd.ExtraFiles) - 1 // ExtraFiles の i 番目は子の fd 3+i
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, lockFDEnv+"="+strconv.Itoa(fd))
}

// AcquireOrInheritLock は親が HandOver で継がせた lock があればそれを持ち、無ければ AcquireLock で取る。
// 継いだ fd は path と同じファイルかを確かめ、子の process が起こす process (gh、rex、sh) へは継がせない
// (継がせると daemon が終わった後も孫が lock を持ち続ける)。確かめられなければ継いだ fd を閉じて取り直す。
func AcquireOrInheritLock(path string) (*os.File, error) {
	value, ok := os.LookupEnv(lockFDEnv)
	if !ok {
		return AcquireLock(path)
	}
	_ = os.Unsetenv(lockFDEnv)
	if f := inheritedLock(value, path); f != nil {
		return f, nil
	}
	return AcquireLock(path)
}

// inheritedLock は fd の番号 value の file が path と同じファイルで、その file で lock を持てているなら返す。
// path と別のファイルの fd には触らない (閉じると、この process の別の用途の fd を壊す)。
func inheritedLock(value, path string) *os.File {
	fd, err := strconv.Atoi(value)
	if err != nil || fd < 3 {
		return nil
	}
	var got syscall.Stat_t
	if syscall.Fstat(fd, &got) != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	want, ok := info.Sys().(*syscall.Stat_t)
	if !ok || want.Dev != got.Dev || want.Ino != got.Ino {
		return nil
	}
	syscall.CloseOnExec(fd)
	f := os.NewFile(uintptr(fd), path)
	// 同じ open file の flock は持ち主から取り直しても成功する。親が離していて別の process が持っていれば外れる。
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil
	}
	return f
}
