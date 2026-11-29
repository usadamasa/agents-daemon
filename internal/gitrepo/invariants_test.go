package gitrepo

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// isolatedGit は git の global と system の設定に依らない環境で git を走らせる。Locate が起こす git も同じ環境にする。
func isolatedGit(t *testing.T) func(dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git が無い")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return func(dir string, args ...string) {
		t.Helper()
		full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// 最初のコミットの前でも後でも、リポジトリの main worktree とその下のディレクトリの Repo は、どちらも main worktree のパスになる。
func TestLocate_コミット前のリポジトリでもmain_worktreeになる(t *testing.T) {
	t.Skip("misc-78: 最初のコミットの前のリポジトリでは `rev-parse --abbrev-ref HEAD` が失敗して Locate がゼロ値を返し、Key が cwd ごとに別になる。")
	git := isolatedGit(t)
	for _, born := range []bool{true, false} {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		repo := filepath.Join(root, "repo")
		git(root, "init", "-q", "-b", "main", repo)
		if born {
			git(repo, "commit", "-q", "--allow-empty", "-m", "init")
		}
		sub := filepath.Join(repo, "sub")
		if err := os.Mkdir(sub, 0o750); err != nil {
			t.Fatal(err)
		}
		for _, cwd := range []string{repo, sub} {
			if got := Locate(cwd).Repo; got != repo {
				t.Errorf("born=%v Locate(%q).Repo = %q, want %q", born, cwd, got, repo)
			}
		}
	}
}

// submodule の中の Repo は、その submodule の main worktree (作業ツリーのパス) になる。
func TestLocate_submoduleの中ではその作業ツリーになる(t *testing.T) {
	t.Skip("misc-78: submodule の common dir は superproject の .git/modules/<name> で、名前が .git でないので Repo が作業ツリーではなく .git/modules/<name> になる。")
	git := isolatedGit(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(root, "lib")
	git(root, "init", "-q", "-b", "main", lib)
	git(lib, "commit", "-q", "--allow-empty", "-m", "lib")
	super := filepath.Join(root, "super")
	git(root, "init", "-q", "-b", "main", super)
	git(super, "commit", "-q", "--allow-empty", "-m", "super")
	git(super, "submodule", "add", "-q", lib, "mod")
	mod := filepath.Join(super, "mod")
	if got := Locate(mod).Repo; got != mod {
		t.Errorf("Locate(%q).Repo = %q, want %q", mod, got, mod)
	}
	if got := Locate(super).Repo; got != super {
		t.Errorf("Locate(%q).Repo = %q, want %q", super, got, super)
	}
}

// randomRemote は GitHub の remote の URL の部品を組み合わせる。`.` と `..` と `.git` の重なりを含める。
func randomRemote(r *rand.Rand) string {
	prefixes := []string{"https://github.com/", "ssh://git@github.com/", "git@github.com:", "github.com/", "https://gitlab.com/"}
	names := []string{"owner", "repo", "a.b", "x-y", "_", ".", "..", ".git", "repo.git", "..git", "", "a b"}
	suffixes := []string{"", ".git", "/", ".git/", ".git.git"}
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	return pick(prefixes) + pick(names) + "/" + pick(names) + pick(suffixes)
}

// ownerRepo が返すのは空か `owner/repo` で、owner と repo はどちらも空でも `.` でも `..` でもない。
func TestOwnerRepo_owner_repoの各要素はパスの名前になる(t *testing.T) {
	t.Skip("misc-79: `https://github.com/../..` に対して `../..` を返す (`[\\w.-]+` が `..` にも当たる)。")
	fixed := []string{"https://github.com/../..", "git@github.com:./.git"}
	for seed := range 2000 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		url := randomRemote(r)
		if seed < len(fixed) {
			url = fixed[seed]
		}
		got := ownerRepo(url)
		if got == "" {
			continue
		}
		owner, repo, ok := strings.Cut(got, "/")
		bad := func(s string) bool { return s == "" || s == "." || s == ".." || strings.Contains(s, "/") }
		if !ok || bad(owner) || bad(repo) {
			t.Fatalf("seed %d url=%q: ownerRepo = %q", seed, url, got)
		}
	}
}
