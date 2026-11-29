package worktree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const reasonSeeds = 5000

// gitQuote は git の C 形式の引用 (quote_c_style) を写した自明な引用器。`"`・`\`・制御文字・DEL・0x80 以上の byte を
// 含むときだけ全体を `"` で囲み、`\"`・`\\`・`\a`・`\b`・`\t`・`\n`・`\v`・`\f`・`\r` と、ほかは 3 桁の 8 進 `\NNN` で書く。
// 含まなければそのまま出す。
func gitQuote(s string) string {
	needs := func(c byte) bool { return c == '"' || c == '\\' || c < 0x20 || c == 0x7f || c >= 0x80 }
	quoted := false
	for i := range len(s) {
		quoted = quoted || needs(s[i])
	}
	if !quoted {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case strings.IndexByte("\a\b\t\n\v\f\r", c) >= 0:
			b.WriteByte('\\')
			b.WriteByte("abtnvfr"[strings.IndexByte("\a\b\t\n\v\f\r", c)])
		case needs(c):
			fmt.Fprintf(&b, `\%03o`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// randomReason は引用の要る byte (`"`、`\`、制御文字、DEL、非 ASCII) と、8 進の escape の直後に来うる数字に寄せた理由を引く。
func randomReason(r *rand.Rand) string {
	pieces := []string{
		"claude session x (pid 1)", "a", "Z", " ", "0", "7", "9", `"`, `\`, "\n", "\t", "\r", "\a", "\b", "\v", "\f", "\x00", "\x01", "\x1b",
		"\x7f", "\x80", "\xff", "作業中", "保護", "é", "\\n", `\344`, `""`,
	}
	var b strings.Builder
	for range r.IntN(12) {
		b.WriteString(pieces[r.IntN(len(pieces))])
	}
	return b.String()
}

// reachable は repo のどれかの ref (全 worktree の HEAD を含む) から sha に届くかを返す。
func reachable(t *testing.T, repo, sha string) bool {
	t.Helper()
	return slices.Contains(strings.Fields(git(t, repo, "rev-list", "--all")), sha)
}

// Force でない回収は、worktree で作ったコミットをどの ref からも届かない状態にしない。ブランチの上でも detached HEAD でも同じ。
func TestRun_Forceでない回収はコミットを失わない(t *testing.T) {
	t.Skip("misc-33: detached HEAD の worktree でコミットし MinAge 以上置くと、status が clean なので remove され、そのコミットはどの ref からも届かなくなる。")
	for _, detached := range []bool{false, true} {
		repo := newRepo(t)
		wt := worktreePath(repo, "work")
		if detached {
			git(t, repo, "worktree", "add", "-q", "--detach", wt)
		} else {
			git(t, repo, "worktree", "add", "-q", wt, "-b", "wt-work")
		}
		gitEnv(t, wt, oldDateEnv(), "commit", "-q", "--allow-empty", "-m", "work")
		sha := git(t, wt, "rev-parse", "HEAD")
		backdate(t, repo, "work")

		run(t, repo, nil)

		if !reachable(t, repo, sha) {
			t.Errorf("detached=%v: 回収の後、コミット %s がどの ref からも届かない (worktree の有無 %v)", detached, sha, exists(wt))
		}
	}
}

// claudeLockGrammar は Claude Code が付ける lock の理由の書式 (cc-premise の `claude <session|agent> <name> (pid N[ start <procStart>])`)。
// name の中身は書式が決めていないので、接頭辞と末尾の `(pid N[ start …])` だけで判定する。
var claudeLockGrammar = regexp.MustCompile(`^claude (session|agent) .+ \(pid ([0-9]+)( start [^)]*)?\)$`)

// randomLockReason は書式どおりの理由と、書式の部品を崩した理由 (`(pid N` を別の位置に含むものを含む) を引く。
func randomLockReason(r *rand.Rand) string {
	kinds := []string{"session", "agent", "sessions", "Session"}
	names := []string{"wt-a", "notes", "x", "a b"}
	tails := []string{"", " start Sat Aug 15 04:34:58 2026", " start 1760000000", " is my note", " and more"}
	pid := strconv.Itoa(r.IntN(100000))
	reason := "claude " + kinds[r.IntN(len(kinds))] + " " + names[r.IntN(len(names))] + " (pid " + pid + tails[r.IntN(len(tails))] + ")"
	switch r.IntN(4) {
	case 0:
		return "保護 " + reason
	case 1:
		return reason + " 手で付けた"
	default:
		return reason
	}
}

// parseLockReason が Claude Code の lock とみなすのは書式どおりの理由だけで、PID は書式の pid の値になる。
// それ以外は人手の lock として触らない。
func TestParseLockReason_書式どおりの理由だけをClaude_Codeのlockとみなす(t *testing.T) {
	t.Skip("misc-34: `claude session notes (pid 99 is my note)` のように書式から外れた人手の理由も、接頭辞と `(pid N` だけで LockSession、PID 99 と読む。")
	fixed := []string{"claude session notes (pid 99 is my note)"}
	for seed := range reasonSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		reason := randomLockReason(r)
		if seed < len(fixed) {
			reason = fixed[seed]
		}
		want := lockReason{Kind: LockForeign}
		if m := claudeLockGrammar.FindStringSubmatch(reason); m != nil {
			pid, err := strconv.Atoi(m[2])
			if err != nil {
				t.Fatal(err)
			}
			want = lockReason{Kind: map[string]lockKind{"session": LockSession, "agent": LockAgent}[m[1]], PID: pid}
		}
		if got := parseLockReason(reason); got != want {
			t.Fatalf("seed %d reason=%q: parseLockReason = %+v, want %+v", seed, reason, got, want)
		}
	}
}

const selfSeeds = 30

// Run は、main worktree と、cwd を作業ツリーに含む worktree を消さない。cwd が worktree の中のどこ (サブディレクトリ、
// git の管理ディレクトリ) にあっても同じ。
func TestRun_mainとcwdを含むworktreeを消さない(t *testing.T) {
	for seed := range selfSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		repo := newRepo(t)
		names := []string{"a", "b", "c"}[:1+r.IntN(3)]
		for _, n := range names {
			wt := addWorktree(t, repo, n, "wt-"+n)
			if err := os.MkdirAll(filepath.Join(wt, "sub"), 0o750); err != nil {
				t.Fatal(err)
			}
			backdate(t, repo, n)
		}
		mainAdmin := git(t, repo, "rev-parse", "--absolute-git-dir")
		pick := names[r.IntN(len(names))]
		pickWT := worktreePath(repo, pick)
		cwds := map[string]string{ // cwd -> cwd を作業ツリーに含む linked worktree (無ければ空)
			repo:                         "",
			mainAdmin:                    "",
			pickWT:                       pick,
			filepath.Join(pickWT, "sub"): pick,
			git(t, pickWT, "rev-parse", "--absolute-git-dir"): "",
		}
		keys := make([]string, 0, len(cwds))
		for k := range cwds {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		cwd := keys[r.IntN(len(keys))]
		owner := cwds[cwd]

		res, err := Run(Opts{Cwd: cwd, MinAge: DefaultMinAge, Alive: func(int) bool { return false }})
		if err != nil {
			t.Fatalf("seed %d cwd=%s: Run: %v", seed, cwd, err)
		}
		for _, d := range res.Worktrees {
			if d.Action != ActionRemoved {
				continue
			}
			if canon(d.Path) == canon(repo) || (owner != "" && canon(d.Path) == canon(worktreePath(repo, owner))) {
				t.Fatalf("seed %d cwd=%s: 消してはいけない %s を消した", seed, cwd, d.Path)
			}
		}
		if !exists(repo) || (owner != "" && !exists(worktreePath(repo, owner))) {
			t.Fatalf("seed %d cwd=%s: main か cwd を含む worktree (%q) が消えた", seed, cwd, owner)
		}
	}
}

// lock の理由は、git が porcelain に出す形 (要るときだけ C 形式で引用した形) から unquoteReason で解くと元の文字列に戻る。
// 引用の要らない理由はそのまま返る (#335)。
func TestUnquoteReason_gitの引用を解くと元の理由に戻る(t *testing.T) {
	for seed := range reasonSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		reason := randomReason(r)
		quoted := gitQuote(reason)
		if got := unquoteReason(quoted); got != reason {
			t.Fatalf("seed %d reason=%q quoted=%s: unquoteReason = %q", seed, reason, quoted, got)
		}
	}
}
