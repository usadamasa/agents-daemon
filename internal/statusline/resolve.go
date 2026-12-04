package statusline

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/apppath"
	"github.com/usadamasa/agents-daemon/internal/daemonstate"
)

// tabName は block の居る rex のタブ (window) の名前を、動いている daemon が書いた status.json から引く。
// statusline は描画のたびに呼ばれるので rex に問い合わせず、daemon が tick ごとに写した名前を読む
// (付け直してから表示に届くまで最大で tick 1 回ぶん遅れる)。daemon が動いていない、status.json が前の daemon の
// もの、block が載っていないときは空。読めないときだけエラーを返す。
func tabName(p apppath.Paths, block string) (string, error) {
	if block == "" {
		return "", nil
	}
	_, snap, err := daemonstate.Running(p)
	if err != nil || snap == nil {
		return "", err
	}
	for _, pane := range snap.Panes {
		if pane.PaneID == block && pane.Rex != nil {
			return pane.Rex.WindowLabel, nil
		}
	}
	return "", nil
}

// gitBranch は dir の branch 名を返す。detached なら "(detached)"、git 管理外か dir が空なら ""。
// branch を 1 fork で取り、空のときだけもう 1 fork でリポジトリかどうかを確かめる。
func gitBranch(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", dir, "branch", "--show-current").Output() // #nosec G204 -- shell を通さず、dir は引数 1 つとして渡る
	if err == nil {
		if branch := strings.TrimSpace(string(out)); branch != "" {
			return branch
		}
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil { // #nosec G204 -- shell を通さず、dir は引数 1 つとして渡る
		return "(detached)"
	}
	return ""
}

// projectBranch は起動元プロジェクトの branch の表示。git 管理外でも 🏠 は出すので、
// 空なら "(detached)" で埋める。
func projectBranch(dir string) string {
	if branch := gitBranch(dir); branch != "" {
		return branch
	}
	return "(detached)"
}

// outsideProject は cwd が起動元 project_dir の外 (別 dir か別プロジェクト) にあるかを返す。
// 前方一致ではなく区切りまで見る (/tmp/foo と /tmp/foobar を区別する)。末尾の `/` と `//` の違いで判定が
// 変わらないよう、Clean してから比べる。どちらかが空なら false。
func outsideProject(cur, project string) bool {
	if cur == "" || project == "" {
		return false
	}
	cur, project = filepath.Clean(cur), filepath.Clean(project)
	if cur == project {
		return false
	}
	return !strings.HasPrefix(cur, strings.TrimSuffix(project, "/")+"/")
}
