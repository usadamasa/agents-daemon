package worklog

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

var now = time.Date(2026, 11, 7, 13, 0, 0, 0, time.UTC)

// memStore はメモリ上の FS に置き、git を起こさない Store。テストの cwd はどれも git の外なので、鍵は
// gitrepo.RepoKey と同じく cwd そのもの。
func memStore() Store {
	s := NewFS(statefsmem.New(), "/state")
	s.repoKey = func(cwd string) string { return cwd }
	return s
}

// cc-premise: 2.1.319 hooks UserPromptSubmit / Stop / SessionStart / SessionEnd の入力の欄 (probe plugin の実測)
func hook(event string, fields ...string) []byte {
	parts := append([]string{`"session_id": "s1"`, `"cwd": "/w"`, `"hook_event_name": "` + event + `"`}, fields...)
	return []byte("{" + strings.Join(parts, ", ") + "}")
}

func mustIngest(t *testing.T, s Store, input []byte, at time.Time) Result {
	t.Helper()
	res, err := s.Ingest(input, at)
	if err != nil {
		t.Fatalf("Ingest(%s) error = %v", input, err)
	}
	return res
}

func mustGet(t *testing.T, s Store, id string) Record {
	t.Helper()
	rec, ok := s.Get(id)
	if !ok {
		t.Fatalf("Get(%s) = 無い", id)
	}
	return rec
}

func TestIngest_UserPromptSubmitが記録を作り最初のpromptを題にする(t *testing.T) {
	s := memStore()
	res := mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "README の表を直して\n2 行目は無視"`), now)
	if !res.Created || res.SessionID != "s1" || res.Event != "UserPromptSubmit" {
		t.Errorf("Result = %+v, want Created", res)
	}
	got := mustGet(t, s, "s1")
	if got.Subject != "README の表を直して" || got.Origin != OriginPrompt || got.Turns != 1 || got.CWD != "/w" {
		t.Errorf("Get() = %+v", got)
	}
	if !got.StartedAt.Equal(now) || !got.UpdatedAt.Equal(now) || got.EndedAt != nil {
		t.Errorf("時刻 = %+v", got)
	}

	// 2 つ目の prompt は題を変えず、turns だけ進む。
	res = mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "次は lint"`), now.Add(time.Minute))
	if res.Created {
		t.Error("2 回目で Created")
	}
	got = mustGet(t, s, "s1")
	if got.Subject != "README の表を直して" || got.Turns != 2 || !got.UpdatedAt.Equal(now.Add(time.Minute)) {
		t.Errorf("2 回目の Get() = %+v", got)
	}
}

// peer の delivery は cross-session-message の包みごと prompt に入る (実測)。題は包みを剥いた本文の 1 行目。
// cc-premise: 2.1.319 peer-messaging delivery の prompt は <cross-session-message …>\n本文\n</cross-session-message>
func TestIngest_peerのdeliveryは包みを剥いて題にする(t *testing.T) {
	s := memStore()
	prompt := `<cross-session-message from=\"uds:/tmp/cc-socks/1.sock\" from-name=\"workspace-fb\" from-mode=\"prompting\">\n` +
		`usadamasa/agents-daemon の issue #368 を設計から進めてほしい。\n- まず測る\n</cross-session-message>`
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "`+prompt+`"`), now)
	if got := mustGet(t, s, "s1").Subject; got != "usadamasa/agents-daemon の issue #368 を設計から進めてほしい。" {
		t.Errorf("Subject = %q", got)
	}
}

// 貼り付けた文面は pasted_content の包みごと prompt に入る (spawn の prompt_file で実測)。題は包みを剥いた中身の 1 行目。
// cc-premise: 2.1.329 input-line 貼り付けは \n<pasted_content id="hex4">\n中身\n</pasted_content id="hex4">\n で包まれ、中身の <pasted_content は <\pasted_content になる
func TestIngest_貼り付けの包みを剥いて題にする(t *testing.T) {
	s := memStore()
	prompt := `\n<pasted_content id=\"10e7\">\n# 依頼: 今日マージした修正を確かめる\n\n本文\n</pasted_content id=\"10e7\">\n`
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "`+prompt+`"`), now)
	if got := mustGet(t, s, "s1").Subject; got != "# 依頼: 今日マージした修正を確かめる" {
		t.Errorf("Subject = %q", got)
	}
}

func TestSubjectOf_貼り付けの包み(t *testing.T) {
	tests := []struct {
		name, prompt, want string
	}{
		{
			name:   "全体が 1 つの貼り付け",
			prompt: "\n<pasted_content id=\"10e7\">\n# 依頼: 直す\n本文\n</pasted_content id=\"10e7\">\n",
			want:   "# 依頼: 直す",
		},
		{
			name:   "打った文の後に貼り付け",
			prompt: "このログを見て\n<pasted_content id=\"ab12\">\nERROR foo\n</pasted_content id=\"ab12\">\n",
			want:   "このログを見て",
		},
		{
			name:   "貼り付けの後に打った文",
			prompt: "<pasted_content id=\"ab12\">\nERROR foo\n</pasted_content id=\"ab12\">\nこれを直して",
			want:   "ERROR foo",
		},
		{
			name: "中身が空白だけの貼り付けの次の貼り付け",
			prompt: "\n<pasted_content id=\"0001\">\n   \n</pasted_content id=\"0001\">\n" +
				"\n<pasted_content id=\"0002\">\n二つ目\n</pasted_content id=\"0002\">\n",
			want: "二つ目",
		},
		{
			name:   "中身が空の貼り付けだけ",
			prompt: "\n<pasted_content id=\"0001\">\n\n</pasted_content id=\"0001\">\n",
			want:   "",
		},
		{
			name: "peer の delivery の中の貼り付け",
			prompt: "<cross-session-message from=\"uds:/tmp/cc-socks/1.sock\">\n" +
				"<pasted_content id=\"beef\">\n依頼の本文\n</pasted_content id=\"beef\">\n</cross-session-message>",
			want: "依頼の本文",
		},
		{
			name:   "打った文に書かれた逃がし済みのタグは本文のまま",
			prompt: "# 依頼: 題が `<\\pasted_content id=\"…\">` になる\n本文",
			want:   "# 依頼: 題が `<\\pasted_content id=\"…\">` になる",
		},
		{
			name:   "id が 16 進 4 桁でないタグは包みではない",
			prompt: "<pasted_content id=\"zz\">\n中身\n</pasted_content id=\"zz\">\n",
			want:   "<pasted_content id=\"zz\">",
		},
		{
			name:   "閉じのタグが無いものは包みではない",
			prompt: "<pasted_content id=\"10e7\">\n中身\n",
			want:   "<pasted_content id=\"10e7\">",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := subjectOf(tt.prompt); got != tt.want {
				t.Errorf("subjectOf(%q) = %q, want %q", tt.prompt, got, tt.want)
			}
		})
	}
}

func TestIngest_題は空行を飛ばして120字で切る(t *testing.T) {
	s := memStore()
	long := strings.Repeat("あ", 130)
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "\n\n  `+long+`"`), now)
	got := mustGet(t, s, "s1").Subject
	if len([]rune(got)) != 121 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "あああ") {
		t.Errorf("Subject = %q (%d runes)", got, len([]rune(got)))
	}
}

// 空の prompt (包みだけ、空白だけ) では題を書かず、次の prompt が題になる。
func TestIngest_空のpromptは題にしない(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "   "`), now)
	got := mustGet(t, s, "s1")
	if got.Subject != "" || got.Origin != "" || got.Turns != 1 {
		t.Errorf("Get() = %+v", got)
	}
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "本題"`), now)
	if got := mustGet(t, s, "s1"); got.Subject != "本題" || got.Origin != OriginPrompt {
		t.Errorf("Get() = %+v", got)
	}
}

func TestIngest_Stopはsummaryを書き記録が無ければ作る(t *testing.T) {
	s := memStore()
	res := mustIngest(t, s, hook("Stop", `"last_assistant_message": "直したのん。\n次は lint。"`), now)
	if !res.Created {
		t.Errorf("Result = %+v, want Created", res)
	}
	got := mustGet(t, s, "s1")
	if got.Summary != "直したのん。" || got.Turns != 0 || got.Subject != "" {
		t.Errorf("Get() = %+v", got)
	}
	mustIngest(t, s, hook("Stop", `"last_assistant_message": "lint も通った"`), now.Add(time.Minute))
	if got := mustGet(t, s, "s1"); got.Summary != "lint も通った" || !got.UpdatedAt.Equal(now.Add(time.Minute)) {
		t.Errorf("Get() = %+v", got)
	}
}

// 最後の prompt と最後の Stop の時刻を残す。依存図が pane の写しより新しい prompt を見分けるのに使う (#469)。
func TestIngest_最後のpromptとStopの時刻を残す(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	got := mustGet(t, s, "s1")
	if got.PromptedAt == nil || !got.PromptedAt.Equal(now) || got.StoppedAt != nil {
		t.Fatalf("prompt の後 = prompted %v / stopped %v", got.PromptedAt, got.StoppedAt)
	}
	mustIngest(t, s, hook("Stop", `"last_assistant_message": "済んだ"`), now.Add(time.Minute))
	got = mustGet(t, s, "s1")
	if !got.PromptedAt.Equal(now) || got.StoppedAt == nil || !got.StoppedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("Stop の後 = prompted %v / stopped %v", got.PromptedAt, got.StoppedAt)
	}
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "次"`), now.Add(2*time.Minute))
	if got := mustGet(t, s, "s1"); !got.PromptedAt.Equal(now.Add(2*time.Minute)) || !got.StoppedAt.Equal(now.Add(time.Minute)) {
		t.Errorf("2 つ目の prompt の後 = prompted %v / stopped %v", got.PromptedAt, got.StoppedAt)
	}
}

// bash は PostToolUse の Bash の入力。stdout は gh が出した文字列。
// cc-premise: 2.1.325 hooks PostToolUse の Bash の tool_input.command と tool_response.stdout (hooks のドキュメント)
func bash(command, stdout string) []byte {
	return hook("PostToolUse", `"tool_name": "Bash"`,
		`"tool_input": {"command": `+strconv.Quote(command)+`}`,
		`"tool_response": {"stdout": `+strconv.Quote(stdout)+`, "stderr": "", "interrupted": false, "isImage": false}`)
}

// gh pr create が出した PR の URL を、出したセッションの記録に参照として残す (#575)。daemon はこの記録で、セッションが
// 終了していても別の branch へ移っていても、PR からそのセッションへの辺を導く (models/prlink の PRAuthor)。
func TestIngest_ghprcreateが出したPRを記録に残す(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	created := "https://github.com/usadamasa/agents-daemon/pull/601\n"
	res := mustIngest(t, s, bash("gh pr create --draft --title t --body-file ./tmp/body.md", created), now.Add(time.Minute))
	if !res.Written || res.Created {
		t.Errorf("Result = %+v, want Written", res)
	}
	got := mustGet(t, s, "s1")
	if want := []string{"pr:usadamasa/agents-daemon#601"}; !reflect.DeepEqual(got.Prs, want) {
		t.Errorf("Prs = %v, want %v", got.Prs, want)
	}
	if got.Turns != 1 || got.Summary != "" {
		t.Errorf("ほかの欄が変わった: %+v", got)
	}

	// 同じ PR は重ねない。別の PR は足す。前置きのある打ち方 (git push の後) も拾う。
	mustIngest(t, s, bash("gh pr create --fill", created), now.Add(2*time.Minute))
	mustIngest(t, s, bash("git push -u origin x && gh pr create --fill", "https://github.com/o/r/pull/7\n"), now.Add(3*time.Minute))
	if got, want := mustGet(t, s, "s1").Prs, []string{"pr:usadamasa/agents-daemon#601", "pr:o/r#7"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Prs = %v, want %v", got, want)
	}
}

// stackSubmit* は gh stack (0.2.1) の submit --auto を Bash ツールから打った stdout の写し。first は 2 つの branch の
// PR を新しく作った回、added は既存の 2 つに branch を 1 つ足して submit し直した回、opened はさらに 1 つ足して
// --open を付けた回。
const (
	stackSubmitFirst = "Checking stack state...\nPushing to origin...\n" +
		"✓ Created PR #1 (https://github.com/usadamasa/gh-stack-output-probe/pull/1) for layer-a\n" +
		"✓ Created PR #2 (https://github.com/usadamasa/gh-stack-output-probe/pull/2) for layer-b\n" +
		"✓ Stack created on GitHub with 2 PRs (stack #3)\n✓ Pushed and synced 2 branches"
	stackSubmitAdded = "Checking stack state...\nPushing to origin...\n" +
		"PR #1 (https://github.com/usadamasa/gh-stack-output-probe/pull/1) for layer-a is up to date\n" +
		"PR #2 (https://github.com/usadamasa/gh-stack-output-probe/pull/2) for layer-b is up to date\n" +
		"✓ Created PR #4 (https://github.com/usadamasa/gh-stack-output-probe/pull/4) for layer-c\n" +
		"✓ Stack updated on GitHub with 3 PRs (stack #3)\n✓ Pushed and synced 3 branches"
	stackSubmitOpened = "Checking stack state...\nPushing to origin...\n" +
		"PR #1 (https://github.com/usadamasa/gh-stack-output-probe/pull/1) for layer-a is up to date\n" +
		"✓ Marked PR #1 (https://github.com/usadamasa/gh-stack-output-probe/pull/1) as ready for review\n" +
		"PR #2 (https://github.com/usadamasa/gh-stack-output-probe/pull/2) for layer-b is up to date\n" +
		"✓ Marked PR #2 (https://github.com/usadamasa/gh-stack-output-probe/pull/2) as ready for review\n" +
		"PR #4 (https://github.com/usadamasa/gh-stack-output-probe/pull/4) for layer-c is up to date\n" +
		"✓ Marked PR #4 (https://github.com/usadamasa/gh-stack-output-probe/pull/4) as ready for review\n" +
		"✓ Created PR #5 (https://github.com/usadamasa/gh-stack-output-probe/pull/5) for layer-d\n" +
		"✓ Stack updated on GitHub with 4 PRs (stack #3)\n✓ Pushed and synced 4 branches"
)

// gh stack submit が作った PR も、gh pr create と同じく出したセッションの記録に残す (#605)。submit は既存の PR の
// 行にも URL を出すが、それは別のセッションが出した PR でありうるので、Created の行の PR だけを残す。
func TestIngest_ghstacksubmitが作ったPRだけを記録に残す(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	res := mustIngest(t, s, bash("gh stack submit --auto", stackSubmitFirst), now.Add(time.Minute))
	if !res.Written {
		t.Errorf("Result = %+v, want Written", res)
	}
	want := []string{"pr:usadamasa/gh-stack-output-probe#1", "pr:usadamasa/gh-stack-output-probe#2"}
	if got := mustGet(t, s, "s1").Prs; !reflect.DeepEqual(got, want) {
		t.Errorf("Prs = %v, want %v", got, want)
	}

	// 既存の PR を submit し直しただけのセッションには、その PR を残さない。前置きのある打ち方も拾う。
	other := memStore()
	mustIngest(t, other, hook("UserPromptSubmit", `"prompt": "p"`), now)
	mustIngest(t, other, bash("git push && gh stack submit --auto", stackSubmitAdded), now.Add(2*time.Minute))
	if got, want := mustGet(t, other, "s1").Prs, []string{"pr:usadamasa/gh-stack-output-probe#4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("submit し直した記録の Prs = %v, want %v", got, want)
	}

	// --open で ready にした既存の PR の行 (Marked) も拾わない。
	opened := memStore()
	mustIngest(t, opened, hook("UserPromptSubmit", `"prompt": "p"`), now)
	mustIngest(t, opened, bash("gh stack submit --auto --open", stackSubmitOpened), now.Add(2*time.Minute))
	if got, want := mustGet(t, opened, "s1").Prs, []string{"pr:usadamasa/gh-stack-output-probe#5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("--open の記録の Prs = %v, want %v", got, want)
	}
}

// stackLink* は gh stack (0.2.1) の link を Bash ツールから打った stdout の写し。first は PR の無い 2 つの branch を
// 結んだ回、added は PR のある 2 つに PR の無い branch を 1 つ足した回、opened は既存の 3 つの PR を番号で結び直して
// --open を付けた回。
const (
	stackLinkFirst = "Checking existing stacks...\nPushing 2 branches to origin...\nLooking up PRs for 2 branches...\n" +
		"Creating 2 PRs...\n" +
		"✓ Created PR #8 (https://github.com/usadamasa/gh-stack-output-probe/pull/8) for probe-717-link (base: main)\n" +
		"✓ Created PR #9 (https://github.com/usadamasa/gh-stack-output-probe/pull/9) for probe-717-link2 (base: probe-717-link)\n" +
		"✓ Created stack with 2 PRs (stack #10)"
	stackLinkAdded = "Checking existing stacks...\nPushing 3 branches to origin...\nLooking up PRs for 3 branches...\n" +
		"Found PR #8 (https://github.com/usadamasa/gh-stack-output-probe/pull/8) for branch probe-717-link\n" +
		"Found PR #9 (https://github.com/usadamasa/gh-stack-output-probe/pull/9) for branch probe-717-link2\n" +
		"Creating 1 PR...\n" +
		"✓ Created PR #11 (https://github.com/usadamasa/gh-stack-output-probe/pull/11) for probe-717-link3 (base: probe-717-link2)\n" +
		"✓ Updated stack to 3 PRs (stack #10)"
	stackLinkOpened = "Checking existing stacks...\nLooking up PRs for 3 branches...\n" +
		"✓ Marked PR #8 (https://github.com/usadamasa/gh-stack-output-probe/pull/8) as ready for review\n" +
		"✓ Marked PR #9 (https://github.com/usadamasa/gh-stack-output-probe/pull/9) as ready for review\n" +
		"✓ Marked PR #11 (https://github.com/usadamasa/gh-stack-output-probe/pull/11) as ready for review\n" +
		"✓ Stack with 3 PRs is already up to date"
)

// gh stack link が PR の無い branch に作った PR も、出したセッションの記録に残す (#717)。既存の PR を結んだだけの行
// (Found、Marked) は別のセッションが出した PR でありうるので拾わない。
func TestIngest_ghstacklinkが作ったPRだけを記録に残す(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	res := mustIngest(t, s, bash("gh stack link probe-717-link probe-717-link2", stackLinkFirst), now.Add(time.Minute))
	if !res.Written {
		t.Errorf("Result = %+v, want Written", res)
	}
	want := []string{"pr:usadamasa/gh-stack-output-probe#8", "pr:usadamasa/gh-stack-output-probe#9"}
	if got := mustGet(t, s, "s1").Prs; !reflect.DeepEqual(got, want) {
		t.Errorf("Prs = %v, want %v", got, want)
	}

	// 既存の PR を結び直しただけのセッションには、その PR を残さない。前置きのある打ち方も拾う。
	other := memStore()
	mustIngest(t, other, hook("UserPromptSubmit", `"prompt": "p"`), now)
	mustIngest(t, other, bash("git push && gh stack link probe-717-link probe-717-link2 probe-717-link3", stackLinkAdded),
		now.Add(2*time.Minute))
	if got, want := mustGet(t, other, "s1").Prs, []string{"pr:usadamasa/gh-stack-output-probe#11"}; !reflect.DeepEqual(got, want) {
		t.Errorf("結び直した記録の Prs = %v, want %v", got, want)
	}

	// --open で ready にした既存の PR の行 (Marked) も拾わない。
	opened := memStore()
	mustIngest(t, opened, hook("UserPromptSubmit", `"prompt": "p"`), now)
	mustIngest(t, opened, bash("gh stack link 8 9 11 --open", stackLinkOpened), now.Add(2*time.Minute))
	if got := mustGet(t, opened, "s1").Prs; len(got) != 0 {
		t.Errorf("--open の記録の Prs = %v, want 空", got)
	}
}

// cwd の repo の鍵を記録に残す (#606)。求めるのは記録を作ったときと cwd が変わったときだけで、同じ cwd の hook では
// 求め直さない。worktree が消えた後の SessionEnd が、worktree のパスになった鍵で上書きしないため。
func TestIngest_cwdのrepoの鍵を残しworktreeが消えても上書きしない(t *testing.T) {
	s, repo, worktree, asked := worktreeStore(t)

	mustIngest(t, s, cwdHook("UserPromptSubmit", repo, `"prompt": "p"`), now)
	if got := mustGet(t, s, "s1"); got.Repo != repo {
		t.Errorf("Repo = %q, want %q", got.Repo, repo)
	}
	mustIngest(t, s, cwdHook("UserPromptSubmit", worktree, `"prompt": "q"`), now.Add(time.Minute))
	mustIngest(t, s, cwdHook("Stop", worktree, `"last_assistant_message": "done"`), now.Add(2*time.Minute))
	if got := mustGet(t, s, "s1"); got.CWD != worktree || got.Repo != repo {
		t.Errorf("worktree に入った後の記録 = cwd %q repo %q", got.CWD, got.Repo)
	}

	removeDir(t, worktree)
	mustIngest(t, s, cwdHook("SessionEnd", worktree, `"reason": "other"`), now.Add(3*time.Minute))
	if got := mustGet(t, s, "s1"); got.Repo != repo {
		t.Errorf("worktree が消えた後の Repo = %q, want %q", got.Repo, repo)
	}
	if want := []string{repo, worktree}; !reflect.DeepEqual(*asked, want) {
		t.Errorf("repo の鍵を求めた cwd = %v, want %v", *asked, want)
	}
}

// worktree へ入った後の hook が来ないまま (割り込みで Stop が来ない) worktree が消えると、SessionEnd が初めて
// 消えた cwd を渡す。無くなった cwd からは鍵を求め直さず、記録の鍵を残す (models/prlink の PRRepoKeyOnCwd の反例)。
func TestIngest_無くなったcwdからはrepoの鍵を求め直さない(t *testing.T) {
	s, repo, worktree, asked := worktreeStore(t)

	mustIngest(t, s, cwdHook("UserPromptSubmit", repo, `"prompt": "p"`), now)
	removeDir(t, worktree)
	mustIngest(t, s, cwdHook("SessionEnd", worktree, `"reason": "other"`), now.Add(time.Minute))
	if got := mustGet(t, s, "s1"); got.CWD != worktree || got.Repo != repo {
		t.Errorf("記録 = cwd %q repo %q, want cwd %q repo %q", got.CWD, got.Repo, worktree, repo)
	}
	if want := []string{repo}; !reflect.DeepEqual(*asked, want) {
		t.Errorf("repo の鍵を求めた cwd = %v, want %v", *asked, want)
	}
}

// worktreeStore は repo とその下の worktree のディレクトリを作り、鍵を求めた cwd を数える Store を返す。鍵は
// ディレクトリがあれば repo、無ければ cwd そのもの (gitrepo.RepoKey が git で引けないときと同じ)。
func worktreeStore(t *testing.T) (Store, string, string, *[]string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	worktree := filepath.Join(repo, ".claude", "worktrees", "x")
	if err := os.MkdirAll(worktree, 0o750); err != nil {
		t.Fatal(err)
	}
	s := memStore()
	asked := &[]string{}
	s.repoKey = func(cwd string) string {
		*asked = append(*asked, cwd)
		if _, err := os.Stat(cwd); err == nil {
			return repo
		}
		return cwd
	}
	return s, repo, worktree, asked
}

func cwdHook(event, cwd string, fields ...string) []byte {
	parts := append([]string{`"session_id": "s1"`, `"cwd": ` + strconv.Quote(cwd), `"hook_event_name": "` + event + `"`}, fields...)
	return []byte("{" + strings.Join(parts, ", ") + "}")
}

func removeDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
}

// PR を作らないコマンドの出力に出た URL (gh pr view、gh pr list、echo) は、出した事実ではないので残さない。
// 記録の無いセッション、Bash でないツールの入力も書かない。
func TestIngest_ghprcreateでなければPRを残さない(t *testing.T) {
	s := memStore()
	url := "https://github.com/o/r/pull/7\n"
	if res := mustIngest(t, s, bash("gh pr create --fill", url), now); res.Written || res.Created {
		t.Errorf("記録の無いセッションで Result = %+v, want 書かない", res)
	}
	if _, ok := s.Get("s1"); ok {
		t.Fatal("記録が作られた")
	}
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	inputs := [][]byte{
		bash("gh pr view 7 --json url", url),
		bash("gh pr list", url),
		bash("echo gh pr create", url),
		bash("gh pr create --fill", "a pull request already exists\n"),
		bash("gh stack view --json", stackSubmitFirst),
		bash("echo gh stack submit", stackSubmitFirst),
		hook("PostToolUse", `"tool_name": "Read"`, `"tool_input": {"file_path": "/x"}`, `"tool_response": {}`),
	}
	for _, in := range inputs {
		if res := mustIngest(t, s, in, now.Add(time.Minute)); res.Written {
			t.Errorf("Ingest(%s) = %+v, want 書かない", in, res)
		}
	}
	if got := mustGet(t, s, "s1"); len(got.Prs) != 0 || !got.UpdatedAt.Equal(now) {
		t.Errorf("Get() = %+v, want PR 無し", got)
	}
}

// SessionStart と SessionEnd は記録があるときだけ書く (prompt を打たずに終わったセッションの記録を残さない)。
func TestIngest_SessionStartとSessionEndは記録が無ければ何もしない(t *testing.T) {
	s := memStore()
	for _, in := range [][]byte{hook("SessionStart", `"source": "startup"`), hook("SessionEnd", `"reason": "prompt_input_exit"`)} {
		if res := mustIngest(t, s, in, now); res.Created || res.Written {
			t.Errorf("Result = %+v, want 書かない", res)
		}
	}
	if _, ok := s.Get("s1"); ok {
		t.Error("記録が作られた")
	}
}

// 記録の無いセッションの resume は何も書かないので、Written も false を返す (#873)。
func TestIngest_記録の無いセッションのresumeはWrittenを返さない(t *testing.T) {
	s := memStore()
	if res := mustIngest(t, s, hook("SessionStart", `"source": "resume"`), now); res.Written || res.Created {
		t.Errorf("Result = %+v, want 書かない", res)
	}
	if _, ok := s.Get("s1"); ok {
		t.Error("記録が作られた")
	}
}

// compact の SessionStart は compactions を 1 つ進める。mod はこの数が増えたのを見てパーキングのメモを伝え直す。
func TestIngest_compactのSessionStartはcompactionsを進める(t *testing.T) {
	s := memStore()
	// 記録が無ければ作らない (ほかの SessionStart と同じ)。
	if res := mustIngest(t, s, hook("SessionStart", `"source": "compact"`), now); res.Written {
		t.Errorf("記録が無いときの Result = %+v, want 書かない", res)
	}
	if _, ok := s.Get("s1"); ok {
		t.Fatal("記録が作られた")
	}

	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	for i, at := range []time.Time{now.Add(time.Hour), now.Add(2 * time.Hour)} {
		res := mustIngest(t, s, hook("SessionStart", `"source": "compact"`), at)
		if !res.Written {
			t.Errorf("%d 回目の Result = %+v, want Written", i+1, res)
		}
		if got := mustGet(t, s, "s1"); got.Compactions != i+1 || !got.UpdatedAt.Equal(at) {
			t.Errorf("%d 回目の後 = compactions %d、updated_at %v", i+1, got.Compactions, got.UpdatedAt)
		}
	}
	// startup と resume は数えない。
	for _, source := range []string{"startup", "resume"} {
		mustIngest(t, s, hook("SessionStart", `"source": "`+source+`"`), now.Add(3*time.Hour))
		if got := mustGet(t, s, "s1"); got.Compactions != 2 {
			t.Errorf("%s の後の compactions = %d, want 2", source, got.Compactions)
		}
	}
}

// subagent の compact も親の session_id で SessionStart (source compact) を呼ぶ。main の会話は置き換わらないので数えない。
// cc-premise: 2.1.337 hooks subagent の compact の SessionStart は agent_id と agent_type を持つ (実測)
func TestIngest_subagentのcompactは数えない(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	res := mustIngest(t, s, hook("SessionStart", `"source": "compact"`, `"agent_id": "a1"`, `"agent_type": "Explore"`), now.Add(time.Hour))
	if res.Written {
		t.Errorf("Result = %+v, want 書かない", res)
	}
	if got := mustGet(t, s, "s1"); got.Compactions != 0 {
		t.Errorf("compactions = %d, want 0", got.Compactions)
	}
}

func TestIngest_SessionEndはendedを書きresumeのSessionStartが消す(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	res := mustIngest(t, s, hook("SessionEnd", `"reason": "prompt_input_exit"`), now.Add(time.Hour))
	if !res.Written || !res.Ended {
		t.Errorf("Result = %+v, want Ended", res)
	}
	got := mustGet(t, s, "s1")
	if got.EndedAt == nil || !got.EndedAt.Equal(now.Add(time.Hour)) || got.EndReason != "prompt_input_exit" || !Ended(got) {
		t.Errorf("Get() = %+v", got)
	}
	// Stop は ended に触れない (EndedStays)。
	mustIngest(t, s, hook("Stop", `"last_assistant_message": "遅れた"`), now.Add(2*time.Hour))
	if got := mustGet(t, s, "s1"); !Ended(got) || got.Summary != "遅れた" {
		t.Errorf("Stop の後 = %+v", got)
	}
	// startup の SessionStart も消さない。resume だけが消す。
	mustIngest(t, s, hook("SessionStart", `"source": "startup"`), now.Add(3*time.Hour))
	if got := mustGet(t, s, "s1"); !Ended(got) {
		t.Errorf("startup の後 = %+v", got)
	}
	mustIngest(t, s, hook("SessionStart", `"source": "resume"`), now.Add(3*time.Hour))
	if got := mustGet(t, s, "s1"); Ended(got) || got.EndReason != "" {
		t.Errorf("resume の後 = %+v", got)
	}
}

func TestSet_人の題とcompanionの題(t *testing.T) {
	s := memStore()
	if _, err := s.Set("s1", Change{Subject: new("x")}, now); err == nil {
		t.Error("記録の無いセッションの Set が通った")
	}
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "最初の prompt"`), now)

	rec, err := s.Set("s1", Change{Inferred: new("推定の題")}, now.Add(time.Minute))
	if err != nil || rec.Inferred != "推定の題" || rec.Subject != "最初の prompt" || rec.Origin != OriginPrompt {
		t.Errorf("Set(inferred) = %+v, %v", rec, err)
	}
	if Title(rec) != "推定の題" {
		t.Errorf("Title() = %q, want 推定の題 (prompt より推定を見せる)", Title(rec))
	}

	rec, err = s.Set("s1", Change{Subject: new("人が直した題")}, now.Add(2*time.Minute))
	if err != nil || rec.Subject != "人が直した題" || rec.Origin != OriginHuman || rec.Inferred != "推定の題" {
		t.Errorf("Set(subject) = %+v, %v", rec, err)
	}
	if Title(rec) != "人が直した題" {
		t.Errorf("Title() = %q, want 人が直した題", Title(rec))
	}
	// 人が直した後の hook と companion は題を書き換えない (HumanSubjectKept)。
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "別の prompt"`), now.Add(3*time.Minute))
	if _, err := s.Set("s1", Change{Inferred: new("別の推定")}, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, s, "s1")
	if got.Subject != "人が直した題" || got.Origin != OriginHuman || Title(got) != "人が直した題" || got.Inferred != "別の推定" {
		t.Errorf("Get() = %+v", got)
	}
	if _, err := s.Set("s1", Change{Subject: new("  ")}, now); err == nil {
		t.Error("空の題が通った")
	}
	if _, err := s.Set("s1", Change{}, now); err == nil {
		t.Error("何も変えない Set が通った")
	}
}

func TestTitle_無ければ空(t *testing.T) {
	if got := Title(Record{}); got != "" {
		t.Errorf("Title() = %q", got)
	}
	if got := Title(Record{Subject: "p", Origin: OriginPrompt}); got != "p" {
		t.Errorf("Title() = %q", got)
	}
}

// Dismiss は終了したと確かめられた記録だけを消す。
func TestDismiss(t *testing.T) {
	s := memStore()
	exited := func(string, time.Time) error { return nil }
	if err := s.Dismiss("s1", exited); err == nil {
		t.Error("無い記録の Dismiss が通った")
	}
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "p"`), now)
	var askedAfter time.Time
	alive := func(_ string, after time.Time) error { askedAfter = after; return errors.New("生きている") }
	if err := s.Dismiss("s1", alive); err == nil || !strings.Contains(err.Error(), "生きている") || !askedAfter.Equal(now) {
		t.Errorf("Dismiss(alive) = %v (asked after %v)", err, askedAfter)
	}
	if _, ok := s.Get("s1"); !ok {
		t.Error("生きているセッションの記録が消えた")
	}
	if err := s.Dismiss("s1", exited); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("s1"); ok {
		t.Error("Dismiss の後に残っている")
	}
}

func TestIngest_rejects(t *testing.T) {
	tests := map[string][]byte{
		"壊れた JSON":           []byte(`{"session_id": `),
		"扱わない hook の入力":      hook("PreToolUse"),
		"session_id が無い":     []byte(`{"hook_event_name": "Stop"}`),
		"ファイル名に使えない session": []byte(`{"session_id": "../x", "hook_event_name": "Stop"}`),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			s := memStore()
			if _, err := s.Ingest(input, now); err == nil {
				t.Error("Ingest() error = nil, want error")
			}
			entries, _ := afero.ReadDir(s.FS, s.Dir)
			for _, e := range entries {
				if e.Name() != lockFile {
					t.Errorf("書かれたファイル = %v, want なし", e.Name())
				}
			}
		})
	}
	if _, err := (Store{}).Ingest(hook("Stop"), now); err == nil {
		t.Error("ゼロ値の Store の Ingest が通った")
	}
}

func TestList_Remove_Prune(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "a"`), now)
	mustIngest(t, s, []byte(`{"session_id": "s2", "cwd": "/w", "hook_event_name": "Stop", "last_assistant_message": "b"}`), now)
	if err := afero.WriteFile(s.FS, filepath.Join(s.Dir, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 || list[0].SessionID != "s1" || list[1].SessionID != "s2" {
		t.Errorf("List() = %+v, %v", list, err)
	}
	rec, _ := s.Get("s2")
	if removed, err := s.RemoveIfUnchanged("s2", rec, nil); err != nil || !removed {
		t.Fatalf("RemoveIfUnchanged() = %v, %v", removed, err)
	}
	if _, ok := s.Get("s2"); ok {
		t.Error("RemoveIfUnchanged の後に残っている")
	}
	if removed, err := s.RemoveIfUnchanged("s2", rec, nil); err != nil || removed {
		t.Errorf("無い記録の RemoveIfUnchanged = %v, %v", removed, err)
	}

	old := now.Add(-Retention - time.Hour)
	for _, name := range []string{"s1.json", "broken.json", lockFile} {
		if err := s.FS.Chtimes(filepath.Join(s.Dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Prune(now)
	if err != nil || n != 2 {
		t.Errorf("Prune() = %d, %v, want 2 (記録と壊れたファイル。lock は消さない)", n, err)
	}
	if _, err := s.FS.Stat(filepath.Join(s.Dir, lockFile)); err != nil {
		t.Errorf("lock が消えた: %v", err)
	}
	if n, err := (Store{}).Prune(now); err != nil || n != 0 {
		t.Errorf("ゼロ値の Prune() = %d, %v", n, err)
	}
	if list, err := (Store{}).List(); list != nil || err != nil {
		t.Errorf("ゼロ値の List() = %v, %v", list, err)
	}
}

// Touch した記録は Prune で消えず、中身も変わらない。触っていない記録は消え、無い記録は作らない。
func TestTouch_keepsRecordFromPrune(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "a"`), now)
	mustIngest(t, s, []byte(`{"session_id": "s2", "cwd": "/w", "hook_event_name": "Stop", "last_assistant_message": "b"}`), now)
	before := mustGet(t, s, "s1")

	old := now.Add(-Retention - time.Hour)
	for _, name := range []string{"s1.json", "s2.json"} {
		if err := s.FS.Chtimes(filepath.Join(s.Dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Touch([]string{"s1", "absent"}, now); err != nil {
		t.Fatalf("Touch() = %v", err)
	}
	if _, err := s.FS.Stat(filepath.Join(s.Dir, "absent.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("無い記録を作った (err=%v)", err)
	}
	if after := mustGet(t, s, "s1"); !reflect.DeepEqual(before, after) {
		t.Errorf("Touch で中身が変わった: %+v → %+v", before, after)
	}

	n, err := s.Prune(now)
	if err != nil || n != 1 {
		t.Errorf("Prune() = %d, %v, want 1 (触っていない s2 だけ)", n, err)
	}
	if _, ok := s.Get("s1"); !ok {
		t.Error("Touch した記録が消えた")
	}
	if _, ok := s.Get("s2"); ok {
		t.Error("触っていない記録が残った")
	}
}

func TestTouch_rejectsInvalidIDAndContinues(t *testing.T) {
	s := memStore()
	mustIngest(t, s, hook("UserPromptSubmit", `"prompt": "a"`), now)
	old := now.Add(-time.Hour)
	if err := s.FS.Chtimes(filepath.Join(s.Dir, "s1.json"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Touch([]string{"../escape", "s1"}, now); err == nil {
		t.Error("ファイル名に使えない ID の Touch が通った")
	}
	info, err := s.FS.Stat(filepath.Join(s.Dir, "s1.json"))
	if err != nil || !info.ModTime().Equal(now) {
		t.Errorf("後ろの ID を触っていない: %v, %v", info, err)
	}
}

func TestTouch_zeroStore(t *testing.T) {
	if err := (Store{}).Touch([]string{"s1"}, now); err != nil {
		t.Errorf("ゼロ値の Touch() = %v", err)
	}
}
