package sessionstate

import (
	"time"

	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// Prune は保持期間 (sessioncontext.Retention) を過ぎた context の sidecar file を削除し、消した数を返す。
// ディレクトリが空文字列 (ゼロ値の Store) または存在しない場合は何もしない。
// 一時ファイルの残骸も消すため、名前で絞らない。
func (s Store) Prune(now time.Time) (int, error) {
	return statefile.PruneDir(s.Context.FS, s.Context.Dir, now.Add(-sessioncontext.Retention))
}
