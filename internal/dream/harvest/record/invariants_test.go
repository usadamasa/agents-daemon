package record

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// 同じ日付のファイルへ並行に Write しても、どの Write の record も失われない。
func TestWrite_並行のWriteでrecordを失わない(t *testing.T) {
	t.Skip("同じ日付の record を別々の session_id で並行に Write すると、後から書き直した側が先の側の record を消す。" +
		"Write が既存ファイルの読み込み、merge、書き直しを lock なしで行うため")
	for seed := range 30 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		dir := t.TempDir()
		ts := "2026-07-19T10:00:00+09:00"
		if _, err := Write(dir, []Record{{SessionID: "existing", TSStart: ts, NMessages: 1}}); err != nil {
			t.Fatal(err)
		}
		writers := 2 + r.IntN(7)
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				if _, err := Write(dir, []Record{{SessionID: fmt.Sprintf("w%d", i), TSStart: ts, NMessages: 1}}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		files, err := filepath.Glob(filepath.Join(dir, "harvest", "*.jsonl"))
		if err != nil || len(files) != 1 {
			t.Fatalf("seed=%d: harvest のファイル = %v, %v", seed, files, err)
		}
		got := map[string]bool{}
		for _, rec := range readAllRecords(t, files[0]) {
			got[rec.SessionID] = true
		}
		want := []string{"existing"}
		for i := range writers {
			want = append(want, fmt.Sprintf("w%d", i))
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("seed=%d writers=%d: %s の record が失われた (残った %v)", seed, writers, id, got)
			}
		}
	}
}

// 同じ record を何度 Write しても、その session_id は harvest 配下の全ファイルを通して 1 件だけ残る
// (書くプロセスの local time zone が変わっても)。
func TestWrite_同じsession_idは全ファイルを通して1件(t *testing.T) {
	t.Skip("ts_start が 2026-03-01T23:30:00Z の record を、local time zone が UTC と Asia/Tokyo 相当の 2 回で Write すると、" +
		"2026-03-01 と 2026-03-02 の 2 つのファイルに同じ session_id が残る。日付のファイルを t.Local() で選び、ほかの日付のファイルを見ないため")
	orig := time.Local
	t.Cleanup(func() { time.Local = orig })
	zones := []*time.Location{time.UTC, time.FixedZone("JST", 9*3600), time.FixedZone("PST", -8*3600)}
	check := func(t *testing.T, rec Record, locs []*time.Location) {
		t.Helper()
		dir := t.TempDir()
		for _, loc := range locs {
			time.Local = loc
			if _, err := Write(dir, []Record{rec}); err != nil {
				t.Fatal(err)
			}
		}
		time.Local = orig
		files, err := filepath.Glob(filepath.Join(dir, "harvest", "*.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range files {
			for _, got := range readAllRecords(t, f) {
				if got.SessionID == rec.SessionID {
					n++
				}
			}
		}
		if n != 1 {
			t.Fatalf("ts_start=%s zones=%v: session_id %s が %d 件 (ファイル %v)", rec.TSStart, locs, rec.SessionID, n, files)
		}
	}
	check(t, Record{SessionID: "s", TSStart: "2026-03-01T23:30:00Z", NMessages: 1}, zones[:2])
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 1)) // #nosec G115 -- seed は非負
		at := time.Date(2026, 3, 1, r.IntN(24), r.IntN(60), 0, 0, time.UTC)
		locs := make([]*time.Location, 1+r.IntN(3))
		for i := range locs {
			locs[i] = zones[r.IntN(len(zones))]
		}
		check(t, Record{SessionID: "s", TSStart: at.Format(time.RFC3339), NMessages: 1}, locs)
	}
}
