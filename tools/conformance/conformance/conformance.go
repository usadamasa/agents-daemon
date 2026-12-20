// Package conformance は、models/ の TLA+ の性質と、それを実装で担保するものの対応を点検する。
//
// 性質は cfg の INVARIANTS と PROPERTIES から集める。どの性質も、担保を挙げる対応表 (CoveredFile) か、まだ担保していない
// ことを理由付きで許す todo (TodoFile) のどちらか 1 行にあればよい。表の読み方は models/README.md が持つ。
package conformance

import (
	"cmp"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	// CoveredFile は実装で担保している性質の対応表。
	CoveredFile = "models/conformance.md"
	// TodoFile は実装での担保がまだ無い性質。
	TodoFile = "models/conformance_todo.md"

	modelCheckFile = "scripts/model-check.sh"
	// uninvestigated は RegenerateTodo が足した行の理由。
	uninvestigated = "未調査"
)

// Report は点検の結果。
type Report struct {
	// Problems は直すべきこと。空なら合格。
	Problems []string
	// Counts は担保の方法 (generated、test) と todo ごとの性質の数。
	Counts map[string]int
}

type property struct{ model, name string }

func (p property) String() string { return p.model + " の " + p.name }

// row は表の 1 行。cells は性質より後ろの欄。
type row struct {
	property
	cells []string
}

// models は cfg と model-check.sh から読んだこと。
type models struct {
	// cfgs は性質から、それを並べる cfg (Gen.cfg を除く)。
	cfgs map[property][]string
	// generated は、テストの入力と答えを書き出す cfg (<Module>Gen.cfg) が並べる性質。
	generated map[property]bool
	// expect は cfg から、model-check.sh の期待 (holds / violated)。
	expect map[string]string
	// unregistered は model-check.sh に無い cfg。
	unregistered []string
}

// Check は root の repo の対応表と todo を点検する。
func Check(root fs.FS) (Report, error) {
	m, covered, todo, err := load(root)
	if err != nil {
		return Report{}, err
	}
	tests, err := loadTests(root)
	if err != nil {
		return Report{}, err
	}
	r := Report{Counts: map[string]int{}}
	add := func(format string, args ...any) { r.Problems = append(r.Problems, fmt.Sprintf(format, args...)) }

	for _, cfg := range m.unregistered {
		add("%s が %s に無い。run の行を足す", cfg, modelCheckFile)
	}
	inCovered := r.rows(m, covered, CoveredFile)
	inTodo := r.rows(m, todo, TodoFile)
	for _, p := range m.properties() {
		switch {
		case inCovered[p] && inTodo[p]:
			add("%s は %s に担保がある。%s の行を消す", p, CoveredFile, TodoFile)
		case !inCovered[p] && !inTodo[p]:
			add("%s が %s にも %s にも無い。担保するテストを書くか、task conformance:todo で todo に足して理由を書く", p, CoveredFile, TodoFile)
		}
	}
	for _, c := range covered {
		if len(c.cells) != 3 {
			add("%s の %s の欄が足りない", CoveredFile, c.property)
			continue
		}
		r.Counts[c.cells[1]]++
		for _, problem := range m.checkCovered(c, tests) {
			add("%s の %s: %s", CoveredFile, c.property, problem)
		}
	}
	for _, t := range todo {
		r.Counts["todo"]++
		if len(t.cells) != 1 || t.cells[0] == "" {
			add("%s の %s に理由が無い", TodoFile, t.property)
		}
	}
	return r, nil
}

// rows は表にある性質を返し、重複と、cfg から消えた性質の行を問題に足す。
func (r *Report) rows(m models, rows []row, file string) map[property]bool {
	seen := map[property]bool{}
	for _, row := range rows {
		if seen[row.property] {
			r.Problems = append(r.Problems, fmt.Sprintf("%s に %s が 2 行ある", file, row.property))
		}
		seen[row.property] = true
		if m.cfgs[row.property] == nil {
			r.Problems = append(r.Problems, fmt.Sprintf("%s の %s はどの cfg にも無い。行を消す", file, row.property))
		}
	}
	return seen
}

func (m models) checkCovered(c row, tests testFiles) []string {
	var problems []string
	cfg, method, evidence := strings.Trim(c.cells[0], "`"), c.cells[1], c.cells[2]
	if !slices.Contains(m.cfgs[c.property], cfg) {
		problems = append(problems, fmt.Sprintf("%s は %s を並べていない", cfg, c.name))
	} else if m.expect[cfg] != "holds" {
		problems = append(problems, fmt.Sprintf("%s は holds でない。モデルで成り立たない性質は todo に置く", cfg))
	}
	if method != "generated" && method != "test" {
		problems = append(problems, fmt.Sprintf("方法 %s は generated か test にする", method))
	}
	if method == "generated" && !m.generated[c.property] {
		problems = append(problems, fmt.Sprintf("%s の Gen.cfg に %s が無い", c.model, c.name))
	}
	bodies, evidenceProblems := tests.resolve(evidence)
	problems = append(problems, evidenceProblems...)
	if method == "generated" {
		problems = append(problems, checkGenerated(bodies)...)
	}
	return problems
}

var (
	runsModel = regexp.MustCompile(`modeltest\.(Replay|GenerateCases)\(`)
	caseTable = regexp.MustCompile(`\w+Gen\.json`)
)

// checkGenerated は、挙げたテストがどれもモデルの入力と答えを使うことを見る。モデルを回さずに表 (<Module>Gen.json) を読む
// テストには、その表を今のモデルと突き合わせるテストも要る。
func checkGenerated(bodies []string) []string {
	var problems []string
	fresh := map[string]bool{}
	for _, b := range bodies {
		if runsModel.MatchString(b) {
			for _, table := range caseTable.FindAllString(b, -1) {
				fresh[table] = true
			}
		}
	}
	for _, b := range bodies {
		table := caseTable.FindString(b)
		switch {
		case runsModel.MatchString(b):
		case table == "":
			problems = append(problems, "挙げたテストがモデルの入力と答えを使わない (modeltest を呼ぶか、Gen.json の表を読む)")
		case !fresh[table]:
			problems = append(problems, table+" を今のモデルと突き合わせるテストを挙げていない")
		}
	}
	return problems
}

// RegenerateTodo は todo の表を作り直す。担保も todo の行も無い性質を足し、担保した性質と cfg から消えた性質の行を落とす。
// 書いてあった理由と表より前の文は残す。
func RegenerateTodo(root fs.FS) (string, error) {
	m, covered, todo, err := load(root)
	if err != nil {
		return "", err
	}
	reasons := map[property]string{}
	for _, t := range todo {
		reasons[t.property] = strings.Join(t.cells, " | ")
	}
	isCovered := map[property]bool{}
	for _, c := range covered {
		isCovered[c.property] = true
	}
	data, err := fs.ReadFile(root, TodoFile)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for line := range strings.Lines(string(data)) {
		b.WriteString(line)
		if strings.HasPrefix(line, "| ---") {
			break
		}
	}
	for _, p := range m.properties() {
		if !isCovered[p] {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s |\n", p.model, p.name, cmp.Or(reasons[p], uninvestigated))
		}
	}
	return b.String(), nil
}

func (m models) properties() []property {
	var out []property
	for p := range m.cfgs {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b property) int {
		return cmp.Or(cmp.Compare(a.model, b.model), cmp.Compare(a.name, b.name))
	})
	return out
}

func load(root fs.FS) (m models, covered, todo []row, err error) {
	if m, err = loadModels(root); err != nil {
		return
	}
	if covered, err = loadTable(root, CoveredFile); err != nil {
		return
	}
	todo, err = loadTable(root, TodoFile)
	return
}

var runPattern = regexp.MustCompile(`(?m)^run models/\S+ \S+ (\S+) (holds|violated)`)

func loadModels(root fs.FS) (models, error) {
	m := models{cfgs: map[property][]string{}, generated: map[property]bool{}, expect: map[string]string{}}
	script, err := fs.ReadFile(root, modelCheckFile)
	if err != nil {
		return m, err
	}
	for _, run := range runPattern.FindAllStringSubmatch(string(script), -1) {
		m.expect[run[1]] = run[2]
	}
	files, err := fs.Glob(root, "models/*/*.cfg")
	if err != nil {
		return m, err
	}
	for _, file := range files {
		data, err := fs.ReadFile(root, file)
		if err != nil {
			return m, err
		}
		cfg, gen := path.Base(file), strings.HasSuffix(file, "Gen.cfg")
		if !gen && m.expect[cfg] == "" {
			m.unregistered = append(m.unregistered, cfg)
		}
		for _, name := range propertiesOf(string(data)) {
			p := property{path.Base(path.Dir(file)), name}
			if gen {
				m.generated[p] = true
			} else {
				m.cfgs[p] = append(m.cfgs[p], cfg)
			}
		}
	}
	return m, nil
}

// cfgKeyword は TLC の cfg の節の始まり。性質の名前は行頭を字下げするか、節の始まりと同じ行に書く。
var cfgKeyword = regexp.MustCompile(`^[A-Z_]+\b`)

// propertiesOf は cfg の INVARIANTS と PROPERTIES の名前を返す。変数の型だけを見る TypeOK は、実装では Go の型が持つので除く。
func propertiesOf(cfg string) []string {
	var out []string
	in := false
	for line := range strings.Lines(cfg) {
		line, _, _ = strings.Cut(line, `\*`)
		if keyword := cfgKeyword.FindString(line); keyword != "" {
			in = slices.Contains([]string{"INVARIANT", "INVARIANTS", "PROPERTY", "PROPERTIES"}, keyword)
			line = line[len(keyword):]
		}
		if !in {
			continue
		}
		for name := range strings.FieldsSeq(line) {
			if !strings.HasSuffix(name, "TypeOK") {
				out = append(out, name)
			}
		}
	}
	return out
}

// loadTable は md の表の行を読む。1 列目がモデル、2 列目が性質。
func loadTable(root fs.FS, file string) ([]row, error) {
	data, err := fs.ReadFile(root, file)
	if err != nil {
		return nil, err
	}
	var rows []row
	body := false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "| ---"):
			body = true
		case !strings.HasPrefix(line, "|"):
			body = false
		case body:
			cells := strings.Split(strings.Trim(line, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if len(cells) < 2 {
				return nil, fmt.Errorf("%s の行の欄が足りない: %s", file, line)
			}
			rows = append(rows, row{property{strings.Trim(cells[0], "`"), strings.Trim(cells[1], "`")}, cells[2:]})
		}
	}
	return rows, nil
}
