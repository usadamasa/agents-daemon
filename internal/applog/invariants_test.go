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
)

const rotateRounds = 300

// 日付の境目で、前日の現行ログがあるところへ複数の Logger (短命の CLI に当たる) が同時に 1 行ずつ書いても、前日の行と
// 書いたすべての行がディレクトリのどれかのファイルに残る。
func TestLogger_日付の境目で並行に書いても行を失わない(t *testing.T) {
	t.Skip("misc-73: 前日の daemon.log があるところへ 2 つ以上の Logger が同時に書くと、rotate の Stat と Rename の間に別の Logger が退避と新しい現行ファイルの作成を済ませ、後の Rename が新しい現行ファイルで退避先を上書きするか、消えた現行ファイルの Rename に失敗して行を捨てる。")
	yesterday := time.Date(2026, 3, 1, 23, 59, 0, 0, time.UTC)
	today := yesterday.Add(2 * time.Minute)
	for round := range rotateRounds {
		r := rand.New(rand.NewPCG(uint64(round), uint64(round))) // #nosec G115 -- round は非負
		writers := 2 + r.IntN(4)
		dir := t.TempDir()
		path := filepath.Join(dir, "daemon.log")
		touch(t, path, "old-line\n", yesterday)

		var start, done sync.WaitGroup
		start.Add(1)
		for i := range writers {
			done.Add(1)
			go func() {
				defer done.Done()
				log := NewLogger(path, func() time.Time { return today })
				defer func() { _ = log.Close() }()
				start.Wait()
				log.Logf("new-%d", i)
			}()
		}
		start.Done()
		done.Wait()

		var all strings.Builder
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			all.WriteString(readLog(t, filepath.Join(dir, e.Name())))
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

// TailLogLines は、1 行が 1 MiB を超えるファイルでも、末尾 n 行 (n 以下なら全部) を返す。
func TestTailLogLines_長い行を含んでも末尾n行を返す(t *testing.T) {
	t.Skip("misc-75: 1 MiB を超える 1 行 (長い reason を持つ events.log の行) があると、bufio.Scanner の上限で ErrTooLong になり、末尾の行を返せない。")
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
