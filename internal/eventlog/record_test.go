package eventlog

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"
)

// lines はログの行から時刻を落としたもの。ファイルが無ければ nil。
func lines(t *testing.T, l Log) []string {
	t.Helper()
	data, err := afero.ReadFile(l.FS, Path(l.StateDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		_, rest, _ := strings.Cut(line, " ")
		out = append(out, rest)
	}
	return out
}

// Record は session を先頭に添えて書き、出来事の名前と引数の形を確かめる。
func TestRecord(t *testing.T) {
	l := memLog()
	if err := l.Record("s1", "mod.deps.failed", []string{"reason=exit 1"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := l.Record("", "ingest-task.failed", []string{"reason=x"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	want := []string{`mod.deps.failed session=s1 reason="exit 1"`, "ingest-task.failed reason=x"}
	if got := lines(t, l); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines = %q, want %q", got, want)
	}
	if err := l.Record("s1", "Bad Event", nil, time.Now()); err == nil {
		t.Errorf("出来事の名前でないものを通した")
	}
	if err := l.Record("s1", "mod.x", []string{"novalue"}, time.Now()); err == nil {
		t.Errorf("key=value でない引数を通した")
	}
	if got := lines(t, l); len(got) != 2 {
		t.Errorf("通さなかった出来事を書いた: %q", got)
	}
}
