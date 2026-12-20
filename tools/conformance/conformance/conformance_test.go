package conformance

import (
	"maps"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// この repo の対応表と todo が、今の cfg とテストに合っている。落ちたら、理由の行が直し方を言う。
func TestCheck_このrepo(t *testing.T) {
	report, err := Check(os.DirFS("../../.."))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range report.Problems {
		t.Error(p)
	}
}

const (
	coveredHead = "# 表\n\n| モデル | 性質 | 実装の cfg | 方法 | 根拠 |\n| --- | --- | --- | --- | --- |\n"
	todoHead    = "# todo\n\n| モデル | 性質 | 理由 |\n| --- | --- | --- |\n"
)

// repo は性質が A (generated)、B (test)、C (todo) の 3 つある、問題の無い repo。
func repo() fstest.MapFS {
	files := map[string]string{
		"scripts/model-check.sh":          "run models/m M M.cfg holds\nrun models/m M MBad.cfg violated\n",
		"models/m/M.cfg":                  "SPECIFICATION Spec\nCONSTANTS\n  X = 1\nINVARIANTS\n  TypeOK\n  A\n  \\* 説明\n  B\nPROPERTIES\n  C\n",
		"models/m/MBad.cfg":               "SPECIFICATION Spec\nINVARIANT A\n",
		"models/m/MGen.cfg":               "SPECIFICATION GenSpec\nCONSTRAINT\n  Emit\nINVARIANTS\n  A\n",
		"internal/m/model_test.go":        "package m\n\nfunc TestModel(t *testing.T) {\n\tmodeltest.Replay(m, s)\n}\n",
		"internal/m/m_test.go":            "package m\n\nfunc TestB(t *testing.T) {\n\tif x {\n\t\tt.Skip(\"条件付き\")\n\t}\n}\n\nfunc TestSkipped(t *testing.T) {\n\tt.Skip(\"反例\")\n}\n",
		"hooks/m.test.tsx":                "test('b の性質', async () => {\n})\n\ntest('表を解く', () => {\n  load('MGen.json')\n})\n",
		"tests/m.bats":                    "@test \"b を守る\" {\n  true\n}\n",
		CoveredFile:                       coveredHead + "| `m` | `A` | `M.cfg` | generated | `m/model_test.go` の `TestModel` |\n| `m` | `B` | `M.cfg` | test | `m/m_test.go` の `TestB`、`m.test.tsx` の `b の性質`、`m.bats` の `b を守る` |\n",
		TodoFile:                          todoHead + "| `m` | `C` | liveness のテストが無い |\n",
		"internal/node_modules/x/skip.go": "",
	}
	out := fstest.MapFS{}
	for name, data := range files {
		out[name] = &fstest.MapFile{Data: []byte(data)}
	}
	return out
}

func edit(name, old, replacement string) func(fstest.MapFS) {
	return func(m fstest.MapFS) {
		before := string(m[name].Data)
		after := strings.Replace(before, old, replacement, 1)
		if before == after {
			panic("置き換えが空振りした: " + old)
		}
		m[name] = &fstest.MapFile{Data: []byte(after)}
	}
}

func both(a, b func(fstest.MapFS)) func(fstest.MapFS) {
	return func(m fstest.MapFS) {
		a(m)
		b(m)
	}
}

func TestCheck(t *testing.T) {
	const b = "| `m` | `B` | `M.cfg` | test |"
	tests := []struct {
		name string
		edit func(fstest.MapFS)
		want string // 空なら問題なし
	}{
		{"揃っている", func(fstest.MapFS) {}, ""},
		{"どちらにも無い性質", edit("models/m/M.cfg", "  B\n", "  B\n  New\n"), "m の New が"},
		{"todoに残った担保済みの性質", edit(TodoFile, "| `m` | `C`", "| `m` | `B` | x |\n| `m` | `C`"), "m の B は"},
		{"cfgに無い性質の対応表の行", edit("models/m/M.cfg", "  B\n", ""), "m の B はどの cfg にも無い"},
		{"cfgに無い性質のtodoの行", edit("models/m/M.cfg", "PROPERTIES\n  C\n", ""), "m の C はどの cfg にも無い"},
		{"理由の無いtodo", edit(TodoFile, "liveness のテストが無い", ""), "m の C に理由が無い"},
		{"同じ性質の2行", edit(TodoFile, "| `m` | `C`", "| `m` | `C` | y |\n| `m` | `C`"), "m の C が 2 行ある"},
		{"改名されたテスト", edit("internal/m/m_test.go", "TestB(", "TestRenamed("), "TestB が internal/m/m_test.go に無い"},
		{"いつもskipするテスト", edit(CoveredFile, "`TestB`", "`TestSkipped`"), "TestSkipped はいつも skip する"},
		{"無いファイル", edit(CoveredFile, "`m/m_test.go`", "`n/n_test.go`"), "n/n_test.go"},
		{"テストを挙げない", edit(CoveredFile, "`m/m_test.go` の `TestB`、`m.test.tsx` の `b の性質`、`m.bats` の `b を守る`", "なんとなく"), "テストが無い"},
		{"反例の出るcfg", edit(CoveredFile, "| `A` | `M.cfg`", "| `A` | `MBad.cfg`"), "MBad.cfg は holds でない"},
		{"性質を持たないcfg", edit(CoveredFile, b, "| `m` | `B` | `MBad.cfg` | test |"), "MBad.cfg は B を並べていない"},
		{"モデルから作っていないテスト", edit(CoveredFile, "`m/model_test.go` の `TestModel`", "`m/m_test.go` の `TestB`"), "モデルの入力と答えを使わない"},
		{"モデルの表を解くjsのテスト", both(
			edit("internal/m/model_test.go", "modeltest.Replay(m, s)", "modeltest.GenerateCases(d, m)\n\tread(\"MGen.json\")"),
			edit(CoveredFile, "`m/model_test.go` の `TestModel`", "`m/model_test.go` の `TestModel`、`m.test.tsx` の `表を解く`")), ""},
		{"表を今のモデルと突き合わせないjsのテスト", edit(CoveredFile, "`m/model_test.go` の `TestModel`", "`m/model_test.go` の `TestModel`、`m.test.tsx` の `表を解く`"), "MGen.json を今のモデルと突き合わせるテストを挙げていない"},
		{"モデルの表を読まないjsのテスト", edit(CoveredFile, "`m/model_test.go` の `TestModel`", "`m/model_test.go` の `TestModel`、`m.test.tsx` の `b の性質`"), "モデルの入力と答えを使わない"},
		{"書き出すcfgに無い性質", edit(CoveredFile, "| `M.cfg` | test | `m/m_test.go` の `TestB`、`m.test.tsx` の `b の性質`、`m.bats` の `b を守る` |", "| `M.cfg` | generated | `m/model_test.go` の `TestModel` |"), "Gen.cfg に B が無い"},
		{"知らない方法", edit(CoveredFile, b, "| `m` | `B` | `M.cfg` | 目視 |"), "方法 目視"},
		{"model-check.shに無いcfg", edit("scripts/model-check.sh", "run models/m M MBad.cfg violated\n", ""), "MBad.cfg が scripts/model-check.sh に無い"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := repo()
			tt.edit(root)
			report, err := Check(root)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(report.Problems, "\n")
			if tt.want == "" && got != "" {
				t.Errorf("問題 = %s, want 無し", got)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("問題 = %q, want %q を含む", got, tt.want)
			}
		})
	}
}

// 作り直した todo は、漏れを足し、担保した行と消えた性質の行を落とし、書いてあった理由を残す。作り直した後は通る。
func TestRegenerateTodo(t *testing.T) {
	root := repo()
	edit("models/m/M.cfg", "  B\n", "  B\n  New\n")(root)
	edit(TodoFile, "| `m` | `C`", "| `m` | `Gone` | x |\n| `m` | `B` | x |\n| `m` | `C`")(root)
	got, err := RegenerateTodo(root)
	if err != nil {
		t.Fatal(err)
	}
	want := todoHead + "| `m` | `C` | liveness のテストが無い |\n| `m` | `New` | 未調査 |\n"
	if got != want {
		t.Errorf("todo =\n%s\nwant\n%s", got, want)
	}
	root[TodoFile] = &fstest.MapFile{Data: []byte(got)}
	report, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Problems) > 0 {
		t.Errorf("作り直した後の問題 = %v", report.Problems)
	}
}

func TestSummary(t *testing.T) {
	report, err := Check(repo())
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"generated": 1, "test": 1, "todo": 1}; !maps.Equal(report.Counts, want) {
		t.Errorf("Counts = %v, want %v", report.Counts, want)
	}
}
