package statefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// PruneDir は dir 直下の通常ファイルのうち mtime が cutoff 以前のものを消し、消した数を返す。
// dir が空文字列 (ゼロ値の Store) または存在しない場合は何もしない。サブディレクトリは触らない。
//
// 拡張子で絞らないのは、置き場の中身が全て書き手の書き出し (と消し損ねた一時ファイル) で、
// 名前で選り分ける意味が無いため。判定に mtime を使うのは中身をパースせずに済ませるためで、
// 壊れたファイルも同じ規則で消える。保持期間は書式の知識なので、cutoff は呼び出し側が
// 各書式の定数から求める。
//
// 走査のあとに別プロセスが消したファイル (ErrNotExist) は数えずに飛ばす。それ以外の失敗では
// そこで止め、それまでに消した数を返す。
func PruneDir(fsys statefs.FS, dir string, cutoff time.Time) (int, error) {
	if dir == "" {
		return 0, nil
	}
	entries, err := afero.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("%s の走査に失敗: %w", dir, err)
	}
	removed := 0
	for _, info := range entries {
		if info.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		if err := fsys.Remove(filepath.Join(dir, info.Name())); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return removed, fmt.Errorf("%s の削除に失敗: %w", info.Name(), err)
		}
		removed++
	}
	return removed, nil
}
