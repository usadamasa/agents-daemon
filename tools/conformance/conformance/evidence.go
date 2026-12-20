package conformance

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// testRoots はテストを探すディレクトリ。
var testRoots = []string{"internal", "cmd", "tools", "hooks", "tests", "gui/frontend/test"}

// testSuffixes はテストのファイルの末尾。
var testSuffixes = []string{"_test.go", ".test.ts", ".test.tsx", ".test.js", ".bats"}

// testFiles はテストのファイルのパスから中身。
type testFiles map[string]string

func isTestFile(name string) bool {
	return slices.ContainsFunc(testSuffixes, func(s string) bool { return strings.HasSuffix(name, s) })
}

func loadTests(root fs.FS) (testFiles, error) {
	tests := testFiles{}
	for _, dir := range testRoots {
		err := fs.WalkDir(root, dir, func(name string, d fs.DirEntry, err error) error {
			switch {
			case errors.Is(err, fs.ErrNotExist) && name == dir:
				return nil
			case err != nil:
				return err
			case d.IsDir() && d.Name() == "node_modules":
				return fs.SkipDir
			case d.IsDir() || !isTestFile(name):
				return nil
			}
			data, err := fs.ReadFile(root, name)
			tests[name] = string(data)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return tests, nil
}

var codePattern = regexp.MustCompile("`([^`]+)`")

// resolve は根拠の欄が挙げるテストの本文と、見つからないものを返す。欄は「`ファイル` の `テスト` と `テスト`」の並びで、
// バッククォートの中はファイルかテストの名前だけにする。
func (f testFiles) resolve(evidence string) (bodies, problems []string) {
	file := ""
	for _, m := range codePattern.FindAllStringSubmatch(evidence, -1) {
		name := m[1]
		if isTestFile(name) {
			var err error
			if file, err = f.find(name); err != nil {
				problems = append(problems, err.Error())
			}
			continue
		}
		if file == "" {
			problems = append(problems, fmt.Sprintf("%s のファイルが決まらない", name))
			continue
		}
		body, ok := testBody(file, f[file], name)
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("テスト %s が %s に無い", name, file))
		case alwaysSkips(body):
			problems = append(problems, fmt.Sprintf("テスト %s はいつも skip する。担保に数えず、性質を todo に置く", name))
		default:
			bodies = append(bodies, body)
		}
	}
	if len(bodies) == 0 && len(problems) == 0 {
		problems = append(problems, "根拠の欄にテストが無い")
	}
	return bodies, problems
}

// find はパスの後ろの部分が name に一致するファイルを返す。
func (f testFiles) find(name string) (string, error) {
	var found []string
	for file := range f {
		if file == name || strings.HasSuffix(file, "/"+name) {
			found = append(found, file)
		}
	}
	if len(found) != 1 {
		slices.Sort(found)
		return "", fmt.Errorf("ファイル %s に当たるテストが %d 個ある %v", name, len(found), found)
	}
	return found[0], nil
}

// testBody は file の中のテスト name の宣言から、行頭の閉じ括弧までを返す。
func testBody(file, content, name string) (string, bool) {
	quoted := regexp.QuoteMeta(name)
	var start string
	switch {
	case strings.HasSuffix(file, ".go"):
		start = `(?m)^func ` + quoted + `\(`
	case strings.HasSuffix(file, ".bats"):
		start = `(?m)^@test "` + quoted + `"`
	default:
		start = "(?m)^test\\(['\"`]" + quoted + "['\"`]"
	}
	loc := regexp.MustCompile(start).FindStringIndex(content)
	if loc == nil {
		return "", false
	}
	body, _, _ := strings.Cut(content[loc[0]:], "\n}")
	return body, true
}

// skipPattern は条件の無い skip (本文の 1 段目の字下げにある skip)。
var skipPattern = regexp.MustCompile(`(?m)^(\tt\.Skipf?\(|  skip\b)`)

func alwaysSkips(body string) bool { return skipPattern.MatchString(body) }
