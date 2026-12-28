package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// osFS は statefile のテストが使う FS。書きかけを読ませない原子性は実際のファイルシステムで確かめる。
var osFS = statefs.OS()

func TestValidSessionID(t *testing.T) {
	for _, ok := range []string{"sess-1", "0f8e2a4c-1b3d-4e5f-8a9b-0c1d2e3f4a5b", "a.b_c"} {
		if !ValidSessionID(ok) {
			t.Errorf("ValidSessionID(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "../x", "a/b", "a b", "日本語", ".", "..", "-x", "--help"} {
		if ValidSessionID(bad) {
			t.Errorf("ValidSessionID(%q) = true (ディレクトリの外へ出られる)", bad)
		}
	}
}

func TestSessionPath(t *testing.T) {
	t.Run("dir 配下に session ID と拡張子で組み立てる", func(t *testing.T) {
		path, err := SessionPath("/state/context", "sess-1", ".json")
		if err != nil || path != "/state/context/sess-1.json" {
			t.Errorf("SessionPath() = %q, %v, want /state/context/sess-1.json, nil", path, err)
		}
	})

	t.Run("パス区切りを含む session ID は拒否する", func(t *testing.T) {
		if _, err := SessionPath("/state", "../../etc/passwd", ".json"); err == nil {
			t.Error("パス区切りを含む session ID が通ってしまった")
		}
	})

	t.Run("空の session ID は空パスとして返す (判断材料無し)", func(t *testing.T) {
		path, err := SessionPath("/state", "", ".json")
		if err != nil || path != "" {
			t.Errorf("SessionPath(\"\") = %q, %v, want \"\", nil", path, err)
		}
	})
}

func TestReadJSON(t *testing.T) {
	t.Run("ファイルが無ければ (false, nil) で v に触らない", func(t *testing.T) {
		v := map[string]int{"keep": 1}
		found, err := ReadJSON(osFS, filepath.Join(t.TempDir(), "missing.json"), &v)
		if found || err != nil {
			t.Errorf("ReadJSON() = %v, %v, want false, nil", found, err)
		}
		if v["keep"] != 1 {
			t.Errorf("v = %v, want untouched", v)
		}
	})

	t.Run("あれば (true, nil) で v を埋める", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.json")
		if err := os.WriteFile(path, []byte(`{"a":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var v map[string]int
		found, err := ReadJSON(osFS, path, &v)
		if !found || err != nil || v["a"] != 1 {
			t.Errorf("ReadJSON() = %v, %v, v = %v, want true, nil, {a:1}", found, err, v)
		}
	})

	t.Run("壊れた JSON はエラー (無いのとは区別する)", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.json")
		if err := os.WriteFile(path, []byte(`{not json`), 0o600); err != nil {
			t.Fatal(err)
		}
		var v map[string]int
		if _, err := ReadJSON(osFS, path, &v); err == nil {
			t.Error("ReadJSON() error = nil, want error")
		}
	})
}

func TestWriteJSONAtomic(t *testing.T) {
	t.Run("親ディレクトリを作り、JSON 1 行と改行を書く。一時ファイルは残らない", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "sub")
		path := filepath.Join(dir, "x.json")
		if err := WriteJSONAtomic(osFS, path, ".x.*", map[string]int{"a": 1}); err != nil {
			t.Fatalf("WriteJSONAtomic() error = %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "{\"a\":1}\n" {
			t.Errorf("content = %q", got)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			t.Errorf("ディレクトリに %d 個のエントリ (一時ファイルが残っている)", len(entries))
		}
	})

	t.Run("JSON にできない値はエラー", func(t *testing.T) {
		if err := WriteJSONAtomic(osFS, filepath.Join(t.TempDir(), "x.json"), ".x.*", make(chan int)); err == nil {
			t.Error("WriteJSONAtomic() error = nil, want error")
		}
	})
}

// Locked は置き場を作り、同じ置き場の fn を 1 つずつ動かす。fn がエラーを返しても lock を外す。
func TestLocked(t *testing.T) {
	t.Run("置き場が無ければ作り、fn のエラーをそのまま返す", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "store")
		want := errors.New("fn の失敗")
		if err := Locked(osFS, dir, ".lock", func() error { return want }); !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Fatalf("置き場が作られていない: %v", err)
		}
		// 失敗の後も lock が外れていれば、次の呼び出しが止まらずに返る。
		if err := Locked(osFS, dir, ".lock", func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("同じ置き場の fn は重ならない", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "store")
		// 読んでから書く操作を lock 無しで並べると、更新が失われて合計が合わなくなる。
		path := filepath.Join(dir, "count.json")
		const workers, rounds = 8, 25
		var wg sync.WaitGroup
		errs := make(chan error, workers*rounds)
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range rounds {
					errs <- Locked(osFS, dir, ".lock", func() error {
						var n int
						if _, err := ReadJSON(osFS, path, &n); err != nil {
							return err
						}
						return WriteJSONAtomic(osFS, path, ".count.*", n+1)
					})
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		var got int
		if _, err := ReadJSON(osFS, path, &got); err != nil || got != workers*rounds {
			t.Fatalf("合計 = %d (err %v), want %d", got, err, workers*rounds)
		}
	})
}
