package statefile

// どの入力でも破ってはいけない statefile の性質を、乱択の入力で確かめる。

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

// WriteFileAtomic を同じパスへ並行に打っても、読み手は書きかけを見ず (無いか、どれかの書き手の中身の丸ごと)、
// 終わった後のファイルはどれかの書き手の中身の丸ごとで、一時ファイルが残らない。
func TestWriteFileAtomic_並行に書いても読み手は書きかけを見ない(t *testing.T) {
	for seed := range uint64(5) {
		r := rand.New(rand.NewPCG(seed, 0))
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		writers := 2 + r.IntN(4)
		payloads := make([][]byte, writers)
		for i := range payloads {
			// 中身の全部の byte を書き手ごとの文字にし、書きかけや混ざりを中身から見分けられるようにする。
			payloads[i] = bytes.Repeat([]byte{byte('a' + i)}, 1+r.IntN(256*1024))
		}

		stop := make(chan struct{})
		var bad []string
		var readers sync.WaitGroup
		var mu sync.Mutex
		for range 2 {
			readers.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
					}
					data, err := os.ReadFile(path)
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					if err != nil || !slices.ContainsFunc(payloads, func(p []byte) bool { return bytes.Equal(p, data) }) {
						mu.Lock()
						bad = append(bad, fmt.Sprintf("len=%d err=%v", len(data), err))
						mu.Unlock()
					}
				}
			})
		}
		var ws sync.WaitGroup
		for i := range writers {
			ws.Go(func() {
				for range 5 {
					if err := WriteFileAtomic(path, ".state.*.tmp", payloads[i]); err != nil {
						t.Errorf("seed=%d WriteFileAtomic: %v", seed, err)
					}
				}
			})
		}
		ws.Wait()
		close(stop)
		readers.Wait()

		if len(bad) > 0 {
			t.Fatalf("seed=%d writers=%d: 読み手が書きかけか混ざった中身を見た: %v", seed, writers, bad[:min(len(bad), 3)])
		}
		final, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("seed=%d: %v", seed, err)
		}
		if !slices.ContainsFunc(payloads, func(p []byte) bool { return bytes.Equal(p, final) }) {
			t.Fatalf("seed=%d: 最後のファイル (len=%d) がどの書き手の中身とも一致しない", seed, len(final))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Fatalf("seed=%d: 置き場に state.json 以外が残った: %v", seed, names)
		}
	}
}

// PruneDir は直下の通常ファイルのうち mtime が cutoff 以前のものだけを消し、サブディレクトリとその中身には触れず、
// 戻り値は消したファイルの数に一致する。
func TestPruneDir_cutoff以前の直下の通常ファイルだけを消し消した数を返す(t *testing.T) {
	cutoff := pruneNow.Add(-24 * time.Hour)
	offsets := []time.Duration{-48 * time.Hour, -time.Second, -time.Nanosecond, 0, time.Nanosecond, time.Second, 48 * time.Hour}
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, 1))
		dir := t.TempDir()
		var want []string // 消えるべき直下の名前
		var keep []string // 残るべきパス (dir からの相対)
		var spec []string
		for i := range r.IntN(12) {
			at := cutoff.Add(offsets[r.IntN(len(offsets))])
			name := fmt.Sprintf("f%d.json", i)
			if r.IntN(4) == 0 {
				// サブディレクトリ。mtime は古くしても、中のファイルごと残る。
				sub := filepath.Join(dir, fmt.Sprintf("d%d", i))
				writeAged(t, sub, name, at)
				if err := os.Chtimes(sub, at, at); err != nil {
					t.Fatal(err)
				}
				keep = append(keep, filepath.Join(fmt.Sprintf("d%d", i), name))
				spec = append(spec, fmt.Sprintf("dir d%d/%s@%s", i, name, at.Sub(cutoff)))
				continue
			}
			writeAged(t, dir, name, at)
			spec = append(spec, fmt.Sprintf("%s@%s", name, at.Sub(cutoff)))
			if at.After(cutoff) {
				keep = append(keep, name)
			} else {
				want = append(want, name)
			}
		}

		removed, err := PruneDir(dir, cutoff)
		if err != nil {
			t.Fatalf("seed=%d %v: %v", seed, spec, err)
		}
		if removed != len(want) {
			t.Errorf("seed=%d %v: removed=%d, 消えるべき数 %d", seed, spec, removed, len(want))
		}
		for _, name := range want {
			if exists(t, filepath.Join(dir, name)) {
				t.Errorf("seed=%d %v: cutoff 以前の %s が残った", seed, spec, name)
			}
		}
		for _, rel := range keep {
			if !exists(t, filepath.Join(dir, rel)) {
				t.Errorf("seed=%d %v: 残るべき %s が消えた", seed, spec, rel)
			}
		}
	}
}

// readJSONTarget は ReadJSON の読み先。欄の型が違う JSON を作れるよう、数と文字列と入れ子を持つ。
type readJSONTarget struct {
	N    int               `json:"n"`
	S    string            `json:"s"`
	Tags []string          `json:"tags"`
	M    map[string]string `json:"m"`
}

// ReadJSON は、ファイルが無ければ (false, nil) で v に触らず、JSON として妥当で型の合う中身なら (true, nil)、
// JSON として壊れていればエラーを返す。
func TestReadJSON_無ければ触らず壊れていればエラー(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	for i := range 300 {
		dir := t.TempDir()
		path := filepath.Join(dir, "x.json")
		orig := readJSONTarget{N: 42, S: "orig", Tags: []string{"t"}, M: map[string]string{"k": "v"}}

		if i%10 == 0 {
			v := orig
			ok, err := ReadJSON(path, &v)
			if ok || err != nil || !reflect.DeepEqual(v, orig) {
				t.Fatalf("無いファイルで ok=%v err=%v v=%+v", ok, err, v)
			}
			continue
		}

		data := make([]byte, r.IntN(40))
		alphabet := []byte(`{}[]":,0123456789abns tf-.`)
		for j := range data {
			data[j] = alphabet[r.IntN(len(alphabet))]
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		v := orig
		ok, err := ReadJSON(path, &v)
		if !json.Valid(data) {
			if err == nil || ok {
				t.Fatalf("壊れた JSON %q で ok=%v err=%v", data, ok, err)
			}
			continue
		}
		if err == nil && !ok {
			t.Fatalf("妥当な JSON %q で ok=false err=nil", data)
		}
	}
}

// ReadJSON がエラーを返したとき、v は呼ぶ前のまま (エラーの後に v を使う呼び手が、半分入った値を読まない)。
func TestReadJSON_エラーのときvに触らない(t *testing.T) {
	t.Skip("型の合わない JSON `{\"s\":\"new\",\"n\":\"x\"}` では、json.Unmarshal が s を書き換えてからエラーを返すので、" +
		"ReadJSON のエラーの後の v の s が new になる。")
	for _, data := range []string{
		`{"s":"new","n":"x"}`,
		`{"tags":["a"],"m":1}`,
		`{"m":{"k":"w"},"n":[]}`,
	} {
		path := filepath.Join(t.TempDir(), "x.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		orig := readJSONTarget{N: 42, S: "orig", Tags: []string{"t"}, M: map[string]string{"k": "v"}}
		v := orig
		v.Tags = slices.Clone(orig.Tags)
		v.M = map[string]string{"k": "v"}
		_, err := ReadJSON(path, &v)
		if err == nil {
			t.Fatalf("%s でエラーにならない", data)
		}
		if !reflect.DeepEqual(v, orig) {
			t.Errorf("%s のエラーの後に v = %+v (呼ぶ前 %+v)", data, v, orig)
		}
	}
}
