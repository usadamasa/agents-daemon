package corpus

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/afero"
)

// WikiLink は auto memory の本文にある [[name]] の 1 箇所。Target は指す先の memory の frontmatter の name。
type WikiLink struct {
	Line   int
	Target string
}

// Line は Markdown の 1 行。N は 1 始まりの行番号。
type Line struct {
	N    int
	Text string
}

var (
	// wikiLinkRe は slug の形の [[name]]。shell の `[[ -f x ]]` のような空白を含むものは当たらない。
	wikiLinkRe   = regexp.MustCompile(`\[\[([A-Za-z0-9][A-Za-z0-9._-]*)\]\]`)
	inlineCodeRe = regexp.MustCompile("`[^`]*`")
)

// WikiLinks は path の [[name]] を行番号付きで拾う。fence と inline code の中はリンクとして読まない。
func WikiLinks(fsys afero.Fs, path string) ([]WikiLink, error) {
	lines, err := ProseLines(fsys, path)
	if err != nil {
		return nil, err
	}
	var out []WikiLink
	for _, l := range lines {
		for _, m := range wikiLinkRe.FindAllStringSubmatch(l.Text, -1) {
			out = append(out, WikiLink{Line: l.N, Target: m[1]})
		}
	}
	return out, nil
}

// ProseLines は path の行のうち fence の外のものを、inline code を除いて返す。
func ProseLines(fsys afero.Fs, path string) ([]Line, error) {
	lines, err := ReadLines(fsys, path)
	if err != nil {
		return nil, err
	}
	var out []Line
	inFence := false
	for _, l := range lines {
		trimmed := strings.TrimSpace(l.Text)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		out = append(out, Line{N: l.N, Text: inlineCodeRe.ReplaceAllString(l.Text, "")})
	}
	return out, nil
}

// ReadLines は path の全行を行番号付きで返す。行の区切りは bufio.ScanLines と同じ (末尾の \r を落とす)。
// 行の長さに上限は置かない。Markdown の 1 行の長さは書き手が決め、長い行で点検ごと止めないため。
func ReadLines(fsys afero.Fs, path string) ([]Line, error) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return nil, fmt.Errorf("%s の読み込み失敗: %w", path, err)
	}
	var out []Line
	text := string(data)
	for n := 1; text != ""; n++ {
		line, rest, found := strings.Cut(text, "\n")
		if !found {
			rest = ""
		}
		out = append(out, Line{N: n, Text: strings.TrimSuffix(line, "\r")})
		text = rest
	}
	return out, nil
}
