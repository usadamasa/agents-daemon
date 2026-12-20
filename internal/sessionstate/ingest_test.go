package sessionstate

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/rexplace"
	"github.com/usadamasa/agents-daemon/internal/sessioncontext"
	"github.com/usadamasa/agents-daemon/internal/statefile"
)

// statusline の stdin を模した入力。
const (
	// inputFull は読まない欄 (total_input_tokens、rate_limits) も持つ、実機の形。
	inputFull = `{
		"session_id": "sess-1",
		"context_window": {"total_input_tokens": 126000, "used_percentage": 63.4},
		"rate_limits": {
			"five_hour": {"used_percentage": 14.5, "resets_at": 1786851000},
			"seven_day": {"used_percentage": 10.2, "resets_at": 1787025600}
		}
	}`
	inputMinimal = `{"session_id": "sess-1", "context_window": {"used_percentage": 12}}`
)

var ingestNow = time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)

func TestIngestStatusline_context(t *testing.T) {
	clearMultiplexerEnv(t)
	t.Run("context を書く", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(inputMinimal), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}

		got := readContextRaw(t, s, "sess-1")
		want := `{"session_id":"sess-1","used_percentage":12,"observed_at":` + itoa(ingestNow.Unix()) + `}` + "\n"
		if got != want {
			t.Errorf("context file = %q, want %q", got, want)
		}
	})

	t.Run("使用率は整数に丸める", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(inputFull), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		if got := readContextRaw(t, s, "sess-1"); !strings.Contains(got, `"used_percentage":63,`) {
			t.Errorf("context file = %q, want used_percentage 63 (63.4 を丸めたもの)", got)
		}
	})

	t.Run("transcript_path と context_window_size は写さない (読む側が無い)", func(t *testing.T) {
		s := memStore()
		input := `{"session_id": "sess-1", "transcript_path": "/x/t.jsonl", "context_window": {"used_percentage": 12, "context_window_size": 200000}}`
		if err := s.IngestStatusline([]byte(input), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		got := readContextRaw(t, s, "sess-1")
		if strings.Contains(got, "transcript_path") || strings.Contains(got, "context_window_size") {
			t.Errorf("context file = %q, want neither transcript_path nor context_window_size", got)
		}
	})

	t.Run("session_name を写す", func(t *testing.T) {
		s := memStore()
		input := `{"session_id": "sess-1", "session_name": "ad-board-cards", "context_window": {"used_percentage": 12}}`
		if err := s.IngestStatusline([]byte(input), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		if got := readContextRaw(t, s, "sess-1"); !strings.Contains(got, `"session_name":"ad-board-cards",`) {
			t.Errorf("context file = %q, want session_name", got)
		}
	})

	t.Run("context_window が無ければ 0 で書く", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(`{"session_id": "sess-1"}`), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		if got := readContextRaw(t, s, "sess-1"); !strings.Contains(got, `"used_percentage":0,`) {
			t.Errorf("context file = %q, want used_percentage 0", got)
		}
	})

	t.Run("毎回書き直す (前回の値が残らない)", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(inputFull), ingestNow); err != nil {
			t.Fatalf("1 回目 error = %v", err)
		}
		if err := s.IngestStatusline([]byte(inputMinimal), ingestNow.Add(5*time.Second)); err != nil {
			t.Fatalf("2 回目 error = %v", err)
		}
		got := readContextRaw(t, s, "sess-1")
		want := `{"session_id":"sess-1","used_percentage":12,"observed_at":` + itoa(ingestNow.Unix()+5) + `}` + "\n"
		if got != want {
			t.Errorf("context file = %q, want %q", got, want)
		}
	})
}

func TestIngestStatusline_guards(t *testing.T) {
	t.Run("session_id が空なら何も書かない", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(`{"context_window": {"used_percentage": 50}}`), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		assertNoFiles(t, s.Context.FS)
	})

	t.Run("session_id が不正ならエラーで何も書かない", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(`{"session_id": "../../etc/passwd"}`), ingestNow); err == nil {
			t.Fatal("エラーが返らなかった")
		}
		assertNoFiles(t, s.Context.FS)
	})

	t.Run("壊れた JSON はエラーで何も書かない", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(`{"session_id": "sess-1", `), ingestNow); err == nil {
			t.Fatal("エラーが返らなかった")
		}
		assertNoFiles(t, s.Context.FS)
	})

	t.Run("書くのは context の 1 ファイルだけで、一時ファイルを残さない", func(t *testing.T) {
		s := memStore()
		if err := s.IngestStatusline([]byte(inputFull), ingestNow); err != nil {
			t.Fatalf("IngestStatusline() error = %v", err)
		}
		if got, want := listFiles(t, s.Context.FS), []string{"/state/context/sess-1.json"}; !reflect.DeepEqual(got, want) {
			t.Errorf("書いたファイル = %v, want %v", got, want)
		}
	})
}

func TestIngestStatuslineWithEnv_multiplexer(t *testing.T) {
	observed := itoa(ingestNow.Unix())
	for _, tt := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "rex の block を書く",
			env:  map[string]string{rexplace.BlockEnv: "block:01a1"},
			want: `{"session_id":"sess-1","used_percentage":12,"observed_at":` + observed +
				`,"multiplexer":{"kind":"rex","block":"block:01a1"}}` + "\n",
		},
		{
			name: "多重化ツールの外なら multiplexer を書かない",
			env:  map[string]string{},
			want: `{"session_id":"sess-1","used_percentage":12,"observed_at":` + observed + `}` + "\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := memStore()
			if err := s.ingestStatuslineWithEnv([]byte(inputMinimal), envOf(tt.env), ingestNow); err != nil {
				t.Fatalf("IngestStatuslineWithEnv() error = %v", err)
			}
			if got := readContextRaw(t, s, "sess-1"); got != tt.want {
				t.Errorf("context file = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIngestStatusline_環境変数からmultiplexerを読む(t *testing.T) {
	clearMultiplexerEnv(t)
	t.Setenv(rexplace.BlockEnv, "block:01a1")
	s := memStore()
	if err := s.IngestStatusline([]byte(inputMinimal), ingestNow); err != nil {
		t.Fatalf("IngestStatusline() error = %v", err)
	}
	got, err := s.Context.ListMultiplexerBlocks(sessioncontext.MultiplexerKindRex)
	if err != nil {
		t.Fatalf("ListMultiplexerBlocks() error = %v", err)
	}
	if want := map[string]string{"block:01a1": "sess-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListMultiplexerBlocks() = %v, want %v", got, want)
	}
}

func readContextRaw(t *testing.T, s Store, sessionID string) string {
	t.Helper()
	path, err := statefile.SessionPath(s.Context.Dir, sessionID, ".json")
	if err != nil {
		t.Fatalf("SessionPath() error = %v", err)
	}
	data, err := afero.ReadFile(s.Context.FS, path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return string(data)
}

// listFiles は fsys にあるファイルのパスを並べる (ディレクトリは数えない)。
func listFiles(t *testing.T, fsys afero.Fs) []string {
	t.Helper()
	var files []string
	err := afero.Walk(fsys, "/", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() error = %v", err)
	}
	return files
}

// assertNoFiles は fsys にファイルが 1 つも無いことを確かめる (ディレクトリだけなら許す)。
func assertNoFiles(t *testing.T, fsys afero.Fs) {
	t.Helper()
	if files := listFiles(t, fsys); len(files) != 0 {
		t.Errorf("書かれてはいけないファイルがある: %v", files)
	}
}
