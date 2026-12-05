package statefsmem

import (
	"os"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// ReadFile、WriteFile、ReadDir は、afero に依存しない component (cmd、runtime) のテストが FS を読み書きする口。
// 振る舞いは os の同名の関数と同じで、WriteFile は親のディレクトリを作らない。

// ReadFile は path の中身を返す。
func ReadFile(fsys statefs.FS, path string) ([]byte, error) {
	return afero.ReadFile(fsys, path)
}

// WriteFile は path へ data を書く。
func WriteFile(fsys statefs.FS, path string, data []byte, perm os.FileMode) error {
	return afero.WriteFile(fsys, path, data, perm)
}

// ReadDir は dir の項目を名前の順に返す。
func ReadDir(fsys statefs.FS, dir string) ([]os.FileInfo, error) {
	return afero.ReadDir(fsys, dir)
}
