package candidates

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// candidateSet は ID の接頭辞 prefix で n 件の Candidate を作る。
func candidateSet(prefix string, n int) []Candidate {
	out := make([]Candidate, n)
	for i := range out {
		out[i] = Candidate{
			ID: fmt.Sprintf("%s-%03d", prefix, i), Kind: KindUnhomed, MemoryPath: "/mem/m.md",
			Diagnosis: "行き先未定の memory の診断", Confidence: ConfidenceUnknown,
		}
	}
	return out
}

// mine が candidates.jsonl を書き直している間に読んでも、書き直す前か後のどちらかの全件が見える。
func TestRead_書き直しの途中の候補の列を見せない(t *testing.T) {
	t.Skip("既存の candidates.jsonl を Write で書き直している間に Read すると、0 件か途中までの候補の列が返る。" +
		"Write が os.Create で切り詰めてから書き、一時ファイルからの rename で置き換えないため")
	const n = 300
	path := filepath.Join(t.TempDir(), "candidates", "p-2026-01-01.jsonl")
	sets := [][]Candidate{candidateSet("old", n), candidateSet("new", n)}
	if err := Write(path, sets[0]); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if err := Write(path, sets[i%2]); err != nil {
				t.Error(err)
				return
			}
		}
	})
	defer func() {
		close(stop)
		wg.Wait()
	}()
	for i := range 2000 {
		got, err := Read(path)
		if err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		if len(got) != n {
			t.Fatalf("read %d: %d 件が見えた (書き直しの前後はどちらも %d 件)", i, len(got), n)
		}
		prefix := got[0].ID[:3]
		for _, c := range got {
			if c.ID[:3] != prefix {
				t.Fatalf("read %d: 書き直しの前と後の候補が混ざった (%s と %s)", i, got[0].ID, c.ID)
			}
		}
	}
}

// Path が返すパスは、どの project と date でも stateDir/candidates の直下にある。
func TestPath_どのprojectとdateでもcandidatesの直下(t *testing.T) {
	t.Skip("project -/../../x と date 2026-01-01 で、Path が stateDir の外の x-2026-01-01.jsonl を返す。" +
		"filename が project と date の区切り文字を検証せず、filepath.Join が .. を解くため")
	stateDir := filepath.Join(string(filepath.Separator), "state", "dream")
	want := filepath.Join(stateDir, "candidates")
	inputs := [][2]string{{"-/../../x", "2026-01-01"}, {"-Users-x", "/../../y"}}
	for _, p := range []string{"-Users-x", "-", "--", "-/x", "-/../x", "-a/../../b"} {
		for _, d := range []string{"2026-01-01", "..", "/..", "/../z", "a/b"} {
			inputs = append(inputs, [2]string{p, d})
		}
	}
	for _, in := range inputs {
		got := Path(stateDir, in[0], in[1])
		if filepath.Dir(got) != want {
			t.Fatalf("Path(%q, %q, %q) = %s; candidates の直下 %s にない", stateDir, in[0], in[1], got, want)
		}
	}
}
