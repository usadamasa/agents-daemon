package applog

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

const rotateRounds = 300

// 日付の境目で、前日の現行ログがあるところへ複数の Logger (短命の CLI に当たる) が同時に 1 行ずつ書いても、前日の行と
// 書いたすべての行がディレクトリのどれかのファイルに残る。
//
// Logger の時計はシステム時刻の今にする。Logger は既存のファイルの最終書き込み日を mtime から取り、書き込みが付ける mtime は
// システム時刻なので、時計を別の日にすると、書いたばかりのファイルが今日でも前日でもない日の分として退避される。
// 本番の Logger は time.Now で動き、この食い違いは起きない。
func TestLogger_日付の境目で並行に書いても行を失わない(t *testing.T) {
	today := time.Now()
	yesterday := today.AddDate(0, 0, -1)
	for round := range rotateRounds {
		r := rand.New(rand.NewPCG(uint64(round), uint64(round))) // #nosec G115 -- round は非負
		writers := 2 + r.IntN(4)
		// OS の FS で回す。link に負けた Logger が開いたままのファイルへ書いた行は、hard link が実体を共有するので
		// 退避先に現れる。statefsmem の Link は中身を写すだけで、この性質を確かめられない。
		fsys := statefs.OS()
		dir := t.TempDir()
		path := filepath.Join(dir, "daemon.log")
		touch(t, fsys, path, "old-line\n", yesterday)

		var start, done sync.WaitGroup
		start.Add(1)
		for i := range writers {
			done.Add(1)
			go func() {
				defer done.Done()
				log := NewLoggerFS(fsys, path, func() time.Time { return today })
				defer func() { _ = log.Close() }()
				start.Wait()
				log.Logf("new-%d", i)
			}()
		}
		start.Done()
		done.Wait()

		var all strings.Builder
		entries, err := afero.ReadDir(fsys, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			fmt.Fprintf(&all, "== %s\n", e.Name())
			all.WriteString(readLog(t, fsys, filepath.Join(dir, e.Name())))
		}
		want := []string{"old-line"}
		for i := range writers {
			want = append(want, fmt.Sprintf("new-%d\n", i))
		}
		for _, w := range want {
			if !strings.Contains(all.String(), w) {
				t.Fatalf("round %d writers=%d: %q が残っていない\n%s", round, writers, w, all.String())
			}
		}
	}
}

// PruneRotated は、現行ファイルの名前に日付 (YYYY-MM-DD) を付けた通常ファイルのうち mtime が now - maxAge より
// 前のものだけを消し、現行ファイル、別の接尾辞、別の名前、ディレクトリには触れない。戻り値は消した数に一致する。
func TestPruneRotated_古い退避済みのファイルだけを消し消した数を返す(t *testing.T) {
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	const maxAge = 14 * 24 * time.Hour
	cutoff := now.Add(-maxAge)
	type entry struct {
		name    string
		rotated bool // 退避済みの名前の形の通常ファイル
		dir     bool
	}
	// 生成の部品。rotated は名前の作り方で決まり、判定の式を写さない。
	kinds := []func(r *rand.Rand) entry{
		func(r *rand.Rand) entry {
			d := time.Date(2025+r.IntN(2), time.Month(1+r.IntN(12)), 1+r.IntN(28), 0, 0, 0, 0, time.UTC)
			return entry{name: "daemon.log." + d.Format("2006-01-02"), rotated: true}
		},
		func(*rand.Rand) entry { return entry{name: "daemon.log"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.bak"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.2026-13-01"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.2026-02-30"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.2026-01-01.gz"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.20260101"} },
		func(*rand.Rand) entry { return entry{name: "events.log.2026-01-01"} },
		func(*rand.Rand) entry { return entry{name: "xdaemon.log.2026-01-01"} },
		func(*rand.Rand) entry { return entry{name: "daemon.log.2026-01-01", dir: true} },
	}
	ages := []time.Duration{-time.Hour, 0, time.Nanosecond, maxAge - time.Second, maxAge, maxAge + time.Nanosecond, 3 * maxAge}
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 2))
		fsys := statefsmem.New()
		dir := logDir
		if err := fsys.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		current := filepath.Join(dir, "daemon.log")
		seen := map[string]bool{}
		var gone, kept []string
		var spec []string
		for range r.IntN(12) {
			e := kinds[r.IntN(len(kinds))](r)
			if seen[e.name] {
				continue
			}
			seen[e.name] = true
			mtime := now.Add(-ages[r.IntN(len(ages))])
			path := filepath.Join(dir, e.name)
			if e.dir {
				if err := fsys.Mkdir(path, 0o750); err != nil {
					t.Fatal(err)
				}
				if err := fsys.Chtimes(path, mtime, mtime); err != nil {
					t.Fatal(err)
				}
			} else {
				touch(t, fsys, path, "x\n", mtime)
			}
			spec = append(spec, fmt.Sprintf("%s@-%s", e.name, now.Sub(mtime)))
			if e.rotated && !e.dir && mtime.Before(cutoff) {
				gone = append(gone, e.name)
			} else {
				kept = append(kept, e.name)
			}
		}

		removed, err := PruneRotated(fsys, current, now, maxAge)
		if err != nil {
			t.Fatalf("seed=%d %v: %v", seed, spec, err)
		}
		if removed != len(gone) {
			t.Errorf("seed=%d %v: removed=%d, 消えるべき数 %d", seed, spec, removed, len(gone))
		}
		for _, name := range gone {
			if _, err := fsys.Stat(filepath.Join(dir, name)); err == nil {
				t.Errorf("seed=%d %v: 古い退避済みの %s が残った", seed, spec, name)
			}
		}
		for _, name := range kept {
			if _, err := fsys.Stat(filepath.Join(dir, name)); err != nil {
				t.Errorf("seed=%d %v: 残るべき %s が消えた: %v", seed, spec, name, err)
			}
		}
	}
}

// TailLogLines は、1 行が 1 MiB を超えるファイルでも、末尾 n 行 (n 以下なら全部) を返す。
func TestTailLogLines_長い行を含んでも末尾n行を返す(t *testing.T) {
	for seed := range 20 {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		count := 1 + r.IntN(6)
		lines := make([]string, count)
		for i := range lines {
			size := 1 + r.IntN(64)
			if i == 0 || r.IntN(3) == 0 {
				size = 1<<20 + r.IntN(4096)
			}
			lines[i] = strings.Repeat(string(rune('a'+i)), size)
		}
		path := filepath.Join(t.TempDir(), "events.log")
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		n := 1 + r.IntN(count+1)
		got, err := TailLogLines(path, n)
		if err != nil {
			t.Fatalf("seed %d lines=%d n=%d: %v", seed, count, n, err)
		}
		want := lines[max(0, count-n):]
		if len(got) != len(want) {
			t.Fatalf("seed %d lines=%d n=%d: %d 行返った, want %d", seed, count, n, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("seed %d n=%d: %d 行目が違う", seed, n, i)
			}
		}
	}
}
