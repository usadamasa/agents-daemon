// Package sessionstate は、statusline がセッション ID をキーに XDG state 配下へ書く
// sidecar file を、statusline の stdin から書き (IngestStatusline)、
// 保持期間を過ぎたものを消す (Prune)。
//
//	context/<session_id>.json        context 使用率と端末多重化ツールの場所 multiplexer。
//	                                 書式は sessioncontext が読み書き両方で持つ
//
// 読むだけの側 (daemon の判定、診断、block の逆引き) は sessioncontext を直接使い、
// このパッケージには依存しない。statusline の cost の台帳は日付で入れ子になり、日付の名前で消すので
// 別パッケージ (statusline/spend) に置く。
//
// statusline は出来事 (新しい assistant message、/compact の完了、permission mode の変更、refreshInterval) で
// 再実行され、idle のセッションでは走らない。
//
// cc-premise: 2.1.310 statusline stdin の context_window と再実行の契機
package sessionstate

import (
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Store は sidecar file の置き場所を持つ。ゼロ値の Store はディレクトリが
// 空文字列で、Prune は何もしないとして振る舞う (state を持たない呼び出し元のテストが
// そのまま書けるようにするため)。
type Store struct {
	Context sessioncontext.Store
}

// New は XDG state ディレクトリ (apppath.Paths.StateDir) から置き場所を導出する。
func New(stateDir string) Store {
	return NewFS(statefs.OS(), stateDir)
}

// NewFS は fsys の上の stateDir から置き場所を導出する。
func NewFS(fsys statefs.FS, stateDir string) Store {
	return Store{Context: sessioncontext.NewFS(fsys, stateDir)}
}
