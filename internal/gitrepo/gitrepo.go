// Package gitrepo は cwd がどのリポジトリのどの branch かを git で求める。依存図の repo の鍵と、
// パーキングのメモの repo が同じ規則になるよう、両方がここを使う。
package gitrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Place は cwd がどの repo のどの branch か。
type Place struct {
	// Repo は main worktree のパス。git の外なら空。
	Repo   string
	Branch string
}

// Locate は git で cwd の repo (main worktree のパス) と branch を求める。git の外や git が無ければゼロ値。
//
// `git worktree list` は linked worktree からでも main worktree を先頭に出すので、同じリポジトリの worktree は
// すべて同じ repo になる。最初のコミットの前のリポジトリと submodule (common dir が `.git/modules/<name>`) でも
// 作業ツリーのパスになる。bare リポジトリはそのディレクトリになる。
func Locate(cwd string) Place {
	if !filepath.IsAbs(cwd) {
		return Place{}
	}
	out, err := exec.Command("git", "-C", cwd, "worktree", "list", "--porcelain", "-z").Output() // #nosec G204 -- shell を通さず、cwd は引数 1 つとして渡る
	if err != nil {
		return Place{}
	}
	record, _, _ := strings.Cut(string(out), "\x00\x00")
	fields := strings.Split(record, "\x00")
	main, ok := strings.CutPrefix(fields[0], "worktree ")
	if !ok || !filepath.IsAbs(main) {
		return Place{}
	}
	if !slices.Contains(fields, "bare") {
		if _, err := os.Lstat(filepath.Join(main, ".git")); err != nil {
			// submodule では先頭が common dir (`.git/modules/<name>`) になる。作業ツリーは common dir の core.worktree。
			top, err := exec.Command("git", "-C", main, "rev-parse", "--show-toplevel").Output() // #nosec G204 -- shell を通さず、main は引数 1 つとして渡る
			if err != nil {
				return Place{}
			}
			main = strings.TrimSpace(string(top))
		}
	}
	// detached HEAD は branch の名前にならない (symbolic-ref が失敗する)。生まれる前の branch は名前になる。
	branch := ""
	if b, err := exec.Command("git", "-C", cwd, "symbolic-ref", "-q", "--short", "HEAD").Output(); err == nil { // #nosec G204 -- shell を通さず、cwd は引数 1 つとして渡る
		branch = strings.TrimSpace(string(b))
	}
	return Place{Repo: filepath.Clean(main), Branch: branch}
}

var githubRemote = regexp.MustCompile(`^(?:[a-z+]+://(?:[^@/]+@)?|[^@/]+@)?github\.com[:/]([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)

// ownerRepo は remote の URL の owner/repo。GitHub の URL でないか、owner か repo が `.` か `..` なら空
// (owner/repo はパスの部品にもなるので、親や自分を指す名前を返さない)。
func ownerRepo(url string) string {
	m := githubRemote.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	owner, repo, _ := strings.Cut(m[1], "/")
	for _, s := range []string{owner, repo} {
		if s == "." || s == ".." {
			return ""
		}
	}
	return m[1]
}

// GitHubRepo は dir の repo の origin が GitHub なら owner/repo を返す。git の外や origin が無ければ空。
func GitHubRepo(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output() // #nosec G204 -- shell を通さず、dir は引数 1 つとして渡る
	if err != nil {
		return ""
	}
	return ownerRepo(strings.TrimSpace(string(out)))
}

// Key は p を求めた cwd の repo の鍵。git の外なら cwd そのものにする。依存図のセッションとパーキングのメモが
// 同じ repo に並ぶよう、鍵の規則はここだけに置く。
func (p Place) Key(cwd string) string {
	if p.Repo != "" {
		return p.Repo
	}
	return cwd
}

// RepoKey は cwd の repo の鍵 (Place.Key)。
func RepoKey(cwd string) string {
	return Locate(cwd).Key(cwd)
}
