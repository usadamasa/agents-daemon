package record

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

func TestMergeAndDedup_LastWins(t *testing.T) {
	existing := []Record{
		{SessionID: "a", NMessages: 1},
		{SessionID: "b", NMessages: 2},
	}
	incoming := []Record{
		{SessionID: "b", NMessages: 5}, // overrides
		{SessionID: "c", NMessages: 3},
	}
	got := mergeAndDedup(existing, incoming)
	if len(got) != 3 {
		t.Fatalf("expected 3 unique sessions, got %d", len(got))
	}
	// sorted by session_id: a, b, c
	if got[0].SessionID != "a" || got[1].SessionID != "b" || got[2].SessionID != "c" {
		t.Errorf("unexpected order: %v", []string{got[0].SessionID, got[1].SessionID, got[2].SessionID})
	}
	if got[1].NMessages != 5 {
		t.Errorf("b should be last-wins with 5, got %d", got[1].NMessages)
	}
}

func TestWriteRecords_Idempotent(t *testing.T) {
	fsys := statefsmem.New()
	outDir := "/state"
	records := []Record{
		{SessionID: "sess1", TSStart: "2026-07-19T10:00:00+09:00", NMessages: 5},
		{SessionID: "sess2", TSStart: "2026-07-19T11:00:00+09:00", NMessages: 3},
	}

	// First run
	if _, err := Write(fsys, outDir, records); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	first, err := afero.ReadFile(fsys, filepath.Join(outDir, "harvest", "2026-07-19.jsonl"))
	if err != nil {
		t.Fatalf("read after first: %v", err)
	}

	// Second run — identical input
	if _, err := Write(fsys, outDir, records); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	second, err := afero.ReadFile(fsys, filepath.Join(outDir, "harvest", "2026-07-19.jsonl"))
	if err != nil {
		t.Fatalf("read after second: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("output differs between identical runs (not idempotent)\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestWriteRecords_DedupAcrossRuns(t *testing.T) {
	fsys := statefsmem.New()
	outDir := "/state"
	initial := []Record{
		{SessionID: "sess1", TSStart: "2026-07-19T10:00:00+09:00", NMessages: 5},
	}
	if _, err := Write(fsys, outDir, initial); err != nil {
		t.Fatalf("initial: %v", err)
	}

	// same session with updated NMessages (session ongoing)
	updated := []Record{
		{SessionID: "sess1", TSStart: "2026-07-19T10:00:00+09:00", NMessages: 20},
	}
	if _, err := Write(fsys, outDir, updated); err != nil {
		t.Fatalf("updated: %v", err)
	}

	got := readAllRecords(t, fsys, filepath.Join(outDir, "harvest", "2026-07-19.jsonl"))
	if len(got) != 1 {
		t.Fatalf("expected 1 record after dedup, got %d", len(got))
	}
	if got[0].NMessages != 20 {
		t.Errorf("last-wins failed: NMessages=%d, want 20", got[0].NMessages)
	}
}

func TestWriteRecords_MultipleDates(t *testing.T) {
	fsys := statefsmem.New()
	outDir := "/state"
	records := []Record{
		{SessionID: "sess1", TSStart: "2026-07-19T10:00:00+09:00", NMessages: 1},
		{SessionID: "sess2", TSStart: "2026-07-20T10:00:00+09:00", NMessages: 1},
	}
	if _, err := Write(fsys, outDir, records); err != nil {
		t.Fatalf("Write: %v", err)
	}

	for _, date := range []string{"2026-07-19", "2026-07-20"} {
		path := filepath.Join(outDir, "harvest", date+".jsonl")
		if _, err := fsys.Stat(path); err != nil {
			t.Errorf("expected %s to exist: %v", path, err)
		}
	}
	// 書き直しは一時ファイル経由なので、日付の jsonl 以外が残らないことを見る
	entries, err := afero.ReadDir(fsys, filepath.Join(outDir, "harvest"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("harvest dir entries = %v, want 2 jsonl files", names)
	}
}

// records が無い run (incremental で新しいセッションが無いとき) は harvest/ を作らない。
// 読み手 (mine の WalkDir、dream の Prune) は無いディレクトリを空として扱う。
func TestWriteRecords_NoRecordsLeavesNoDirectory(t *testing.T) {
	fsys := statefsmem.New()
	outDir := "/state"
	if _, err := Write(fsys, outDir, nil); err != nil {
		t.Fatalf("Write(nil): %v", err)
	}
	if _, err := fsys.Stat(filepath.Join(outDir, "harvest")); !os.IsNotExist(err) {
		t.Errorf("harvest/ の Stat = %v, want not exist", err)
	}
}

func TestWriteRecords_SkipsCorruptedExistingLines(t *testing.T) {
	fsys := statefsmem.New()
	outDir := "/state"
	harvestDir := filepath.Join(outDir, "harvest")
	if err := fsys.MkdirAll(harvestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(harvestDir, "2026-07-19.jsonl")
	corrupted := "{not json\n" + `{"session_id":"good","ts_start":"2026-07-19T10:00:00+09:00","n_messages":1}` + "\n"
	if err := afero.WriteFile(fsys, dst, []byte(corrupted), 0o644); err != nil {
		t.Fatal(err)
	}

	incoming := []Record{
		{SessionID: "new", TSStart: "2026-07-19T11:00:00+09:00", NMessages: 2},
	}
	if _, err := Write(fsys, outDir, incoming); err != nil {
		t.Fatalf("Write should tolerate corruption: %v", err)
	}
	got := readAllRecords(t, fsys, dst)
	ids := make([]string, 0, len(got))
	for _, r := range got {
		ids = append(ids, r.SessionID)
	}
	want := "good,new"
	joined := strings.Join(ids, ",")
	if joined != want {
		t.Errorf("expected ids=%q, got %q", want, joined)
	}
}

func readAllRecords(t *testing.T, fsys statefs.FS, path string) []Record {
	t.Helper()
	f, err := fsys.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []Record
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("unmarshal %q: %v", line, err)
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
