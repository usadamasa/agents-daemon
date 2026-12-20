// Package modeltest は、models/ の TLA+ のモデルから作った入力と答えで実装を動かし、答えと違う動きを挙げる。
// テストだけが使う。方式と範囲は models/README.md が持つ。
package modeltest

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// State はモデルから見た実装の状態。欄の名前から値の TLA+ の表記 (TRUE、2、prompt) を引く。
type State map[string]string

func (s State) String() string {
	fields := make([]string, 0, len(s))
	for _, k := range slices.Sorted(maps.Keys(s)) {
		fields = append(fields, k+"="+s[k])
	}
	return strings.Join(fields, " ")
}

// Step は操作 1 つと、モデルが決めるその前後の状態。
type Step struct {
	Op            string
	Before, After State
}

// Pair は、Before でどちらが先に動いてもよい操作 2 つ。
type Pair struct {
	A, B   string
	Before State
}

// Model はモデルから書き出した入力と答え。
type Model struct {
	Steps []Step
	Pairs []Pair

	// after は状態と操作から、操作の後の状態を引く。
	after map[string]map[string]State
}

// answer は before で op を行った後の状態。モデルがその組を書き出していなければ nil。
func (m Model) answer(before State, op string) State {
	return m.after[before.String()][op]
}

// Generate は dir の <module>.tla を <module>.cfg で TLC に掛け、書き出された step と pair を読む。
func Generate(dir, module string) (Model, error) {
	out, err := runTLC(dir, module)
	if err != nil {
		return Model{}, err
	}
	return parse(out)
}

func parse(out string) (Model, error) {
	m := Model{after: map[string]map[string]State{}}
	for line := range strings.Lines(out) {
		f := splitLine(line)
		switch {
		case f[0] == "step" && len(f) == 4:
			if err := m.addStep(Step{Op: f[1], Before: parseState(f[2]), After: parseState(f[3])}); err != nil {
				return Model{}, err
			}
		case f[0] == "pair" && len(f) == 4:
			m.Pairs = append(m.Pairs, Pair{A: f[1], B: f[2], Before: parseState(f[3])})
		case f[0] == "step" || f[0] == "pair":
			return Model{}, fmt.Errorf("書き出しの行を読めない: %s", line)
		}
	}
	// 書式が変わって 1 行も読めないと、何も動かさないテストが通る。
	if len(m.Steps) == 0 || len(m.Pairs) == 0 {
		return Model{}, fmt.Errorf("モデルの書き出しを読めない (step %d、pair %d):\n%s", len(m.Steps), len(m.Pairs), out)
	}
	return m, nil
}

// splitLine は PrintT の 1 行を欄に分ける。PrintT は文字列を引用符で囲み、中の引用符を \ で逃がす。値の中の引用符は
// 要らないので落とす。
func splitLine(line string) []string {
	return strings.Split(strings.NewReplacer(`"`, "", `\`, "").Replace(strings.TrimSpace(line)), ";")
}

func (m *Model) addStep(s Step) error {
	key := s.Before.String()
	if m.after[key] == nil {
		m.after[key] = map[string]State{}
	}
	// 同じ状態の同じ操作の答えが割れるなら、State に要る欄が落ちている。
	if prev := m.after[key][s.Op]; prev != nil && prev.String() != s.After.String() {
		return fmt.Errorf("%s で %s の答えが 2 つある: %s と %s", key, s.Op, prev, s.After)
	}
	m.after[key][s.Op] = s.After
	m.Steps = append(m.Steps, s)
	return nil
}

var fieldPattern = regexp.MustCompile(`(\w+) \|-> (\w+)`)

// parseState は TLA+ の record の表記から、値が record でない欄を読む。入れ子の record は中の欄だけを残す。
func parseState(s string) State {
	state := State{}
	for _, m := range fieldPattern.FindAllStringSubmatch(s, -1) {
		state[m[1]] = m[2]
	}
	return state
}

// runTLC は module の標準出力を返す。exit 0 でなければ error。
func runTLC(dir, module string) (out string, err error) {
	tlc, err := exec.LookPath("tlc")
	if err != nil {
		return "", fmt.Errorf("tlc が無い (devShell の中で回す): %w", err)
	}
	if err := statModels(dir); err != nil {
		return "", err
	}
	main, err := filepath.Abs(filepath.Join(dir, module))
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp("", "modeltest-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	// 書き出す側は TLC の値を worker 1 つで使う (WorkGen.tla の Once)。
	cmd := exec.Command(tlc, "-workers", "1", "-metadir", filepath.Join(work, "states"), "-config", main+".cfg", main+".tla") // #nosec G204 -- テストが models/ のパスを渡す
	cmd.Dir = work
	// 標準モジュールの展開先を分ける理由は scripts/model-check.sh と同じ。
	cmd.Env = append(os.Environ(), fmt.Sprintf("JAVA_TOOL_OPTIONS=%s -Djava.io.tmpdir=%s -XX:ParallelGCThreads=1", os.Getenv("JAVA_TOOL_OPTIONS"), work))
	data, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("TLC が失敗した: %w\n%s", err, data)
	}
	return string(data), nil
}

// statModels は dir のモデルを stat し、go test の cache の鍵に載せる。TLC が別の process で読むだけだと、モデルを変えても
// 前の結果が (cached) で返る。
func statModels(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
