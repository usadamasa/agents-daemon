package spawn

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
)

// uuidForm は Claude Code の --session-id が受ける形 (小文字の 16 進の 8-4-4-4-12)。
var uuidForm = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// 起こすセッションの ID は UUID の形 (小文字、36 文字) で、fork_from はそれと別の UUID。repo は絶対パスで実在し、
// 本文は空白だけでない。どれかを破る入力では、多重化ツールに session もタブも作らせず、block も引かせない。
func FuzzRunner_Run_起こす入力の形(f *testing.F) {
	for _, s := range [][4]string{
		{repoHome, "本文", "", ""},
		{repoHome, "本文", givenSID, ""},
		{repoHome, "本文", "", givenSID},
		{repoHome, "本文", givenSID, givenSID},
		{repoHome, "本文", strings.ToUpper(givenSID), ""},
		{repoHome, "本文", "", newSID},
		{repoHome, " \n\t", "", ""},
		{"example-repo", "本文", "", ""},
		{"/src/home/missing", "本文", "", ""},
		{repoHome + "/", "本文", "", ""},
		{repoHome, "本文", "0f2e9c4d-5a6b-4c7d-8e9f-a0b1c2d3e4fg", ""},
		{repoHome, "本文", "0f2e9c4d5a6b-4c7d-8e9f-a0b1c2d3e4f5-", "x"},
		{repoHome, "-p", "", ""},
	} {
		f.Add(s[0], s[1], s[2], s[3])
	}
	f.Fuzz(func(t *testing.T, repo, prompt, sessionID, forkFrom string) {
		host := &fakeHost{}
		req := Request{Repo: repo, Prompt: prompt, SessionID: sessionID, ForkFrom: forkFrom, CallerBlock: callerBlock}
		r := runner(host)
		// 相対パスでも実在すると答え、絶対パスの検査を Stat に任せられないようにする。
		r.Stat = func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(path, "example-repo") {
				return os.Stat(".")
			}
			return nil, os.ErrNotExist
		}
		_, err := r.Run(context.Background(), req)
		id := sessionID
		if id == "" {
			id = newSID
		}
		valid := strings.HasPrefix(repo, "/") && strings.HasSuffix(repo, "example-repo") &&
			strings.TrimSpace(prompt) != "" &&
			uuidForm.MatchString(id) &&
			(forkFrom == "" || (uuidForm.MatchString(forkFrom) && forkFrom != id))
		if !valid {
			if err == nil {
				t.Fatalf("Run(%+v) は通った, want 入力の検査で落ちる", req)
			}
			if len(host.runs) != 0 || len(host.resolved) != 0 {
				t.Fatalf("Run(%+v) は落ちたのに多重化ツールを呼んだ: runs=%+v resolved=%q", req, host.runs, host.resolved)
			}
			return
		}
		if err != nil {
			t.Fatalf("Run(%+v) error = %v, want 通る", req, err)
		}
		if len(host.runs) != 1 {
			t.Fatalf("Run(%+v) の Host の呼び出し = %+v, want 1 回", req, host.runs)
		}
	})
}
