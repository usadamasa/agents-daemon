package unloggedtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const probeEnv = "UNLOGGEDTEST_PROBE"

// TestProbe は TestParse_今のgoが書く記録を読める の子として、記録に残る操作を 1 つずつ行う。
func TestProbe(t *testing.T) {
	if os.Getenv(probeEnv) == "" {
		t.Skip("TestParse_今のgoが書く記録を読める の子としてだけ動く")
	}
	src, err := filepath.Abs("unloggedtest.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src) // #nosec G304 -- このパッケージのソース
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := os.Stat(filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("一時ディレクトリに x がある")
	}
}

// 今の go が書く記録を parse が読め、子が触った一時ディレクトリの外の入力を拾う。go を上げて記録の形式が
// 変わったとき、ここで落ちる。
func TestParse_今のgoが書く記録を読める(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "testlog")
	// #nosec G204 -- 自分自身のテストバイナリを起こし直す
	cmd := exec.Command(os.Args[0], "-test.run=^TestProbe$", "-test.count=1", "-test.testlogfile="+logPath)
	cmd.Env = append(os.Environ(), probeEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("子のテストが失敗した: %v\n%s", err, out)
	}
	f, err := os.Open(logPath) // #nosec G304 -- テストが一時ディレクトリに作ったパス
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	got, err := parse(f, tempRoots())
	if err != nil {
		t.Fatalf("今の go の記録を読めない: %v", err)
	}
	src, err := filepath.Abs("unloggedtest.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []entry{{"getenv", probeEnv}, {"stat", src}, {"open", src}} {
		if !slices.Contains(got, want) {
			t.Errorf("記録から %v を拾えていない: %v", want, got)
		}
	}
	for _, e := range got {
		if under(e.name, tempRoots()) {
			t.Errorf("一時ディレクトリの下の %v を載せ直そうとしている", e)
		}
	}
}

func TestParse(t *testing.T) {
	temps := []string{"/tmp/t"}
	got, err := parse(strings.NewReader(strings.Join([]string{
		testlogHeader,
		"getenv HOME",
		"getenv HOME",
		"getenv " + childEnv,
		"stat /tmp/t/001/a",
		"open /tmp/t",
		"stat /tmp/tt/a",
		"open testdata/x",
		"",
	}, "\n")), temps)
	if err != nil {
		t.Fatal(err)
	}
	want := []entry{{"getenv", "HOME"}, {"stat", "/tmp/tt/a"}, {"open", "testdata/x"}}
	if !slices.Equal(got, want) {
		t.Errorf("parse = %v, want %v", got, want)
	}
}

// 形式の読めない記録は error になり、黙って行を落とさない。
func TestParse_読めない記録はerror(t *testing.T) {
	for name, log := range map[string]string{
		"空":         "",
		"先頭の行が違う":   "# test log v2\ngetenv HOME\n",
		"操作名を知らない":  testlogHeader + "\nreadlink /a\n",
		"区切りが無い":    testlogHeader + "\ngetenv\n",
		"名前が空":      testlogHeader + "\nstat \n",
		"chdir した": testlogHeader + "\nchdir /a\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := parse(strings.NewReader(log), nil); err == nil {
				t.Errorf("parse = %v, want error", got)
			}
		})
	}
}
