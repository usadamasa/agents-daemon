package statusline

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/usadamasa/agents-daemon/internal/claudesessions"
)

// peerName は ListAgents の名前を、Claude Code の登録簿 (claudesessions) で sessionID から引く。stdin の
// session_name は会話の題で、名前を付けずに起動したセッションの ListAgents の名前は入らない。登録簿の中身の形は
// docs に無い (claudesessions の cc-premise)。claudeDir か sessionID が空、登録簿に生きている自分が無いときは空。
// 読めないときだけエラーを返す。
//
// cc-premise: 2.1.336 statusline session_name に既定の表示名 (my-app-3f) は入らない。`claude agents --json` は動いている interactive のセッションを出さない
func peerName(claudeDir, sessionID string) (string, error) {
	if claudeDir == "" || sessionID == "" {
		return "", nil
	}
	s, ok, err := claudesessions.New(claudeDir).Find(sessionID)
	if err != nil || !ok {
		return "", err
	}
	return s.Name, nil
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
