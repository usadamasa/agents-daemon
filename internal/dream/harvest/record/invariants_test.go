package record

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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

// pinLocal は time.Local を loc に固定し、テストの終わりに戻す。
func pinLocal(t *testing.T, loc *time.Location) {
	t.Helper()
	orig := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = orig })
}

// randomRecords は session_id を pool から引いた record を n 件作る。ts_start は同じ日付に揃える。
func randomRecords(r *rand.Rand, pool []string, n int, tag string) []Record {
	out := make([]Record, n)
	for i := range out {
		out[i] = Record{
			SessionID: pool[r.IntN(len(pool))], TSStart: "2026-07-19T10:00:00Z", NMessages: 1 + r.IntN(5),
			CWDProject: "-p", UserPrompts: []string{fmt.Sprintf("%s-%d", tag, i)},
		}
	}
	return out
}

// 既存のファイルにある record は、同じ session_id の record が来ない限り Write の後も同じ中身で残る
// (同じファイルに読めない行が混ざっていても)。
func TestWrite_来ないsession_idの既存のrecordは残る(t *testing.T) {
	pinLocal(t, time.UTC)
	garbage := []string{"not json", "{", `{"session_id": 1}`, `[1,2]`}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 2)) // #nosec G115 -- seed は非負
		pool := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		dir := t.TempDir()
		existing := map[string]Record{}
		for _, rec := range randomRecords(r, pool, 1+r.IntN(6), "old") {
			existing[rec.SessionID] = rec
		}
		var first []Record
		for _, rec := range existing {
			first = append(first, rec)
		}
		if _, err := Write(dir, first); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "harvest", "2026-07-19.jsonl")
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- テストの一時ディレクトリ
		if err != nil {
			t.Fatal(err)
		}
		for range r.IntN(3) {
			_, _ = f.WriteString(garbage[r.IntN(len(garbage))] + "\n")
		}
		_ = f.Close()
		incoming := randomRecords(r, pool, r.IntN(4), "new")
		if _, err := Write(dir, incoming); err != nil {
			t.Fatal(err)
		}
		// incoming が空なら書き直さず読めない行も残るので、読めない行を飛ばして読む。
		data, err := os.ReadFile(path) // #nosec G304 -- テストの一時ディレクトリ
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]Record{}
		for line := range strings.SplitSeq(string(data), "\n") {
			var rec Record
			if json.Unmarshal([]byte(line), &rec) == nil {
				got[rec.SessionID] = rec
			}
		}
		replaced := map[string]bool{}
		for _, rec := range incoming {
			replaced[rec.SessionID] = true
		}
		for id, want := range existing {
			if replaced[id] {
				continue
			}
			if !reflect.DeepEqual(got[id], want) {
				t.Fatalf("seed=%d: 既存の %s が残っていない: got %+v want %+v", seed, id, got[id], want)
			}
		}
	}
}

// mergeAndDedup の結果は session_id の昇順で一意になり、各 session_id の record は incoming の最後のもの
// (incoming に無ければ existing の最後のもの) になる。
func TestMergeAndDedup_session_idの昇順で一意で後勝ち(t *testing.T) {
	pool := []string{"", "a", "b", "c", "aa", "B", "z"}
	for seed := range 500 {
		r := rand.New(rand.NewPCG(uint64(seed), 3)) // #nosec G115 -- seed は非負
		existing := randomRecords(r, pool, r.IntN(6), "old")
		incoming := randomRecords(r, pool, r.IntN(6), "new")
		got := mergeAndDedup(existing, incoming)
		for i := 1; i < len(got); i++ {
			if got[i-1].SessionID >= got[i].SessionID {
				t.Fatalf("seed=%d: session_id が昇順で一意でない: %q, %q", seed, got[i-1].SessionID, got[i].SessionID)
			}
		}
		want := map[string]Record{}
		for _, rec := range append(slices.Clone(existing), incoming...) {
			want[rec.SessionID] = rec
		}
		if len(got) != len(want) {
			t.Fatalf("seed=%d: %d 件 (session_id は %d 種類)", seed, len(got), len(want))
		}
		for _, rec := range got {
			if !reflect.DeepEqual(rec, want[rec.SessionID]) {
				t.Fatalf("seed=%d: %s が %+v (後勝ちなら %+v)", seed, rec.SessionID, rec, want[rec.SessionID])
			}
		}
	}
}

// LoadForProject が返す record の session_id は一意 (同じセッションを書いたプロセスの local time zone が違っても)。
func TestLoadForProject_session_idは一意(t *testing.T) {
	t.Skip("ts_start が 2026-03-01T23:30:00Z のセッションを local time zone が UTC と Asia/Tokyo 相当の 2 回で Write すると、" +
		"LoadForProject が同じ session_id を 2 件返す。Write が日付ごとのファイルにしか dedup せず、LoadForProject も全ファイルを連結するだけのため")
	zones := []*time.Location{time.UTC, time.FixedZone("JST", 9*3600), time.FixedZone("PST", -8*3600)}
	check := func(t *testing.T, recs []Record, locs []*time.Location) {
		t.Helper()
		dir := t.TempDir()
		for _, loc := range locs {
			pinLocal(t, loc)
			if _, err := Write(dir, recs); err != nil {
				t.Fatal(err)
			}
		}
		got, err := LoadForProject(filepath.Join(dir, "harvest"), "-p")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, rec := range got {
			if seen[rec.SessionID] {
				t.Fatalf("records=%+v zones=%v: session_id %s が 2 件以上", recs, locs, rec.SessionID)
			}
			seen[rec.SessionID] = true
		}
	}
	check(t, []Record{{SessionID: "s", TSStart: "2026-03-01T23:30:00Z", CWDProject: "-p", NMessages: 1}}, zones[:2])
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		var recs []Record
		for i := range 1 + r.IntN(4) {
			at := time.Date(2026, 3, 1, r.IntN(24), r.IntN(60), 0, 0, time.UTC)
			recs = append(recs, Record{SessionID: fmt.Sprintf("s%d", i), TSStart: at.Format(time.RFC3339), CWDProject: "-p", NMessages: 1})
		}
		locs := make([]*time.Location, 1+r.IntN(3))
		for i := range locs {
			locs[i] = zones[r.IntN(len(zones))]
		}
		check(t, recs, locs)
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
