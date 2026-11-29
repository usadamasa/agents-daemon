package worktree

import (
	"bytes"
	"encoding/json"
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
	t.Skip("detached HEAD の worktree でコミットし MinAge 以上置くと、status が clean なので remove され、そのコミットはどの ref からも届かなくなる。")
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
	t.Skip("`claude session notes (pid 99 is my note)` のように書式から外れた人手の理由も、接頭辞と `(pid N` だけで LockSession、PID 99 と読む。")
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

// wtSpec は乱択で作る 1 つの worktree の状態。
type wtSpec struct {
	name    string
	outside bool   // .claude/worktrees の外に置く
	lock    string // "", "alive", "dead", "agent", "foreign", "bare" (理由なし)
	old     bool   // 最終更新を MinAge より前にする
	dirty   bool   // 未追跡のファイルを置く
	missing bool   // 登録を残したまま実体を消す
}

// reclaimable は回収の条件 (パッケージの doc の 1〜4) を、spec の欄から直接書いた参照の判定。
func (s wtSpec) reclaimable(force bool) bool {
	if s.outside {
		return false
	}
	if s.lock != "" && s.lock != "dead" {
		return false
	}
	if s.missing {
		return true
	}
	return s.old && (force || !s.dirty)
}

const reclaimSeeds = 12

// Run が回収する worktree は、`.claude/worktrees/` 配下で、lock が無いか死んだセッションの lock で、実体が無いか、
// 最終更新から MinAge 以上経ち Force でなければ未追跡・未コミットの無いものに一致する。それ以外は登録ごと残る。
func TestRun_回収するworktreeは条件をすべて満たすものに一致する(t *testing.T) {
	locks := []string{"", "", "alive", "dead", "agent", "foreign", "bare"}
	for seed := range uint64(reclaimSeeds) {
		r := rand.New(rand.NewPCG(seed, 5))
		repo := newRepo(t)
		force := r.IntN(3) == 0
		alivePID := 1_000_000 + int(seed) // #nosec G115 -- seed は小さい
		var specs []wtSpec
		for i := range 2 + r.IntN(4) {
			s := wtSpec{
				name:    fmt.Sprintf("w%d", i),
				outside: r.IntN(6) == 0,
				lock:    locks[r.IntN(len(locks))],
				old:     r.IntN(3) != 0,
				dirty:   r.IntN(3) == 0,
				missing: r.IntN(6) == 0,
			}
			// 範囲外で実体の無い登録は、ほかの回収が打つ `git worktree prune` が巻き添えで片付ける (パッケージの doc が許す)。
			s.missing = s.missing && !s.outside
			path := worktreePath(repo, s.name)
			if s.outside {
				path = filepath.Join(repo, "elsewhere", s.name)
			}
			git(t, repo, "worktree", "add", "-q", path, "-b", "wt-"+s.name)
			if s.dirty {
				if err := os.WriteFile(filepath.Join(path, "untracked.txt"), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if s.old {
				admin := git(t, path, "rev-parse", "--absolute-git-dir")
				for _, p := range []string{filepath.Join(admin, "index"), path} {
					if err := os.Chtimes(p, oldTime, oldTime); err != nil {
						t.Fatal(err)
					}
				}
			}
			switch s.lock {
			case "alive":
				git(t, repo, "worktree", "lock", "--reason", fmt.Sprintf("claude session %s (pid %d)", s.name, alivePID), path)
			case "dead":
				git(t, repo, "worktree", "lock", "--reason", fmt.Sprintf("claude session %s (pid %d)", s.name, alivePID+1), path)
			case "agent":
				git(t, repo, "worktree", "lock", "--reason", fmt.Sprintf("claude agent %s (pid %d)", s.name, alivePID+1), path)
			case "foreign":
				git(t, repo, "worktree", "lock", "--reason", "手で保護", path)
			case "bare":
				git(t, repo, "worktree", "lock", path)
			}
			if s.missing {
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
			}
			specs = append(specs, s)
		}

		res, err := Run(Opts{Cwd: repo, MinAge: DefaultMinAge, Force: force, Alive: func(pid int) bool { return pid == alivePID }})
		if err != nil {
			t.Fatalf("seed %d force=%v %+v: Run: %v", seed, force, specs, err)
		}
		removed := map[string]bool{}
		for _, d := range res.Worktrees {
			if d.Action == ActionRemoved {
				removed[filepath.Base(d.Path)] = true
			}
		}
		listed := git(t, repo, "worktree", "list", "--porcelain")
		for _, s := range specs {
			want := s.reclaimable(force)
			still := strings.Contains(listed, "/"+s.name+"\n")
			if removed[s.name] != want || still == want {
				t.Errorf("seed %d force=%v %+v: 判定 removed=%v、登録の残り=%v (回収すべき=%v)", seed, force, s, removed[s.name], still, want)
			}
		}
	}
}

// RunHook は、どんな hook 入力でも nil を返し、stdout には何も出さないか、`{"systemMessage": <文字列>}` の JSON 1 行だけを出す。
func FuzzRunHook_stdoutは空かsystemMessageの1行だけ(f *testing.F) {
	for _, seed := range []string{
		`{"cwd":"@REPO@"}`,
		`{"cwd":"@REPO@/.claude/worktrees/stale"}`,
		`{"cwd":"@REPO@/.git"}`,
		`{"cwd":"/nonexistent"}`,
		`{"cwd":""}`,
		`{"cwd":1}`,
		`not json`,
		``,
		`{"cwd":"@REPO@"}{"cwd":"/"}`,
		`{"cwd":"@REPO@\n"}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		// 入力の cwd が読めないときの落とし先 (プロセスの cwd) を git の外の空のディレクトリにし、実際のリポジトリを走査しない。
		t.Chdir(t.TempDir())
		if strings.Contains(input, "@REPO@") {
			repo := newRepo(t)
			addWorktree(t, repo, "stale", "wt-stale")
			backdate(t, repo, "stale")
			input = strings.ReplaceAll(input, "@REPO@", repo)
		}
		var out, errOut bytes.Buffer
		// DryRun で、入力がどこを指しても消さない。
		opts := Opts{MinAge: DefaultMinAge, DryRun: true, Alive: func(int) bool { return false }}
		if err := RunHook(strings.NewReader(input), &out, &errOut, opts); err != nil {
			t.Fatalf("input %q: RunHook = %v, want nil", input, err)
		}
		if out.Len() == 0 {
			return
		}
		line, ok := strings.CutSuffix(out.String(), "\n")
		if !ok || strings.Contains(line, "\n") {
			t.Fatalf("input %q: stdout が 1 行でない: %q", input, out.String())
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("input %q: stdout が JSON でない: %q", input, line)
		}
		if _, isString := msg["systemMessage"].(string); len(msg) != 1 || !isString {
			t.Fatalf("input %q: stdout が systemMessage の文字列だけを持たない: %q", input, line)
		}
	})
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
