package mention

// models/noterepo の NoteRepo.tla から作った入力と答え (NoteRepoGen.tla) を、実物の inNote に解かせる。依存図のアプリの
// 同じ決め方 (links.js の edgeNoteRepo) は、ここで今のモデルと突き合わせた NoteRepoGen.json を links.model.test.js が解く。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/modeltest"
	"github.com/usadamasa/agents-daemon/internal/ref"
)

// github は NoteRepo.tla の repo を owner/repo にする。
var github = map[string]string{"r1": "o/r1", "r2": "o/r2", "nolink": ""}

// noteEnd はモデルの端点。参照は種類を kind にする。GitHub の owner/repo は大文字小文字を区別しないので、before の参照だけ
// 大文字で書き、同じ repo と数えることも見る。
func noteEnd(in modeltest.State, side, kind string) end {
	e := end{Ref: "sid:s1", Repo: github[in[side+"Home"]]}
	if in[side+"Kind"] == "ref" {
		repo := github[in[side+"Ref"]]
		if side == "before" {
			repo = strings.ToUpper(repo)
		}
		e.Ref = kind + ":" + repo + "#" + in[side+"Num"]
	}
	return e
}

// noteRule は辺の note から、#N を補った repo を返す。補わなければ空。
type noteRule func(note string, ends [2]end) string

func realRule(note string, ends [2]end) string {
	ms := inNote(note, ends, nil)
	if len(ms) == 0 {
		return ""
	}
	return ms[0].Repo
}

// noteDiffs は rule の答えがモデルと違う入力を返す。参照が pr: か issue: かはモデルに無く、答えを変えない。
func noteDiffs(cases []modeltest.Case, rule noteRule) []string {
	var diffs []string
	for _, c := range cases {
		for _, kinds := range [][2]string{{"pr", "pr"}, {"pr", "issue"}, {"issue", "pr"}, {"issue", "issue"}} {
			ends := [2]end{noteEnd(c.Input, "before", kinds[0]), noteEnd(c.Input, "after", kinds[1])}
			if got, want := rule("#"+c.Input["n"], ends), github[c.Answer]; !strings.EqualFold(got, want) {
				diffs = append(diffs, fmt.Sprintf("%v の #%s\n  実装   %q\n  モデル %q", ends, c.Input["n"], got, want))
			}
		}
	}
	return diffs
}

func TestInNote_モデルの答えどおりに補う(t *testing.T) {
	cases, err := modeltest.GenerateCases(filepath.Join("..", "..", "models", "noterepo"), "NoteRepoGen")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("実物のinNote", func(t *testing.T) {
		for _, d := range noteDiffs(cases, realRule) {
			t.Error(d)
		}
	})
	t.Run("links.jsの表が今のモデルと同じ", func(t *testing.T) {
		want, err := modeltest.EncodeCases(cases)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join("..", "..", "gui", "frontend", "test", "fixtures", "NoteRepoGen.json"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Error("NoteRepoGen.json がモデルと違う。go run ./tools/conformance cases で作り直す")
		}
	})
	// 比べ方が甘いと、どの決め方も通る。NoteRepo の violated の cfg と同じ、辺の向きで選ぶ決め方を落とすことを確かめる。
	matches := func(note string, e end) bool { return strings.HasSuffix(e.Ref, note) }
	own := func(e end) string {
		if it, ok := ref.ParseItem(e.Ref); ok {
			return it.Repo
		}
		return e.Repo
	}
	for name, rule := range map[string]noteRule{
		"afterで補う決め方は落ちる":  func(_ string, ends [2]end) string { return ends[1].Repo },
		"beforeで補う決め方は落ちる": func(_ string, ends [2]end) string { return own(ends[0]) },
		"両端の番号が合えばbeforeで補う決め方は落ちる": func(note string, ends [2]end) string {
			if matches(note, ends[0]) && matches(note, ends[1]) {
				return own(ends[0])
			}
			return realRule(note, ends)
		},
		"番号が合わなければbeforeで補う決め方は落ちる": func(note string, ends [2]end) string {
			if !matches(note, ends[0]) && !matches(note, ends[1]) {
				return own(ends[0])
			}
			return realRule(note, ends)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if len(noteDiffs(cases, rule)) == 0 {
				t.Error("モデルの答えどおりに補った")
			}
		})
	}
}
