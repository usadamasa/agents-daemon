package wire

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// SessionView の decode は任意の入力で panic しない。成功したら、読むキー (revision、session_id、windows、各 window の
// window_id と layers、各 layer の blocks、各 block の block_id) がどれも null でない値で揃っている。
// 失敗したら、decode 先の値を変えない。
func FuzzSessionViewUnmarshal(f *testing.F) {
	for _, s := range []string{
		`{"revision":3,"session_id":"s","label":"x","windows":[{"window_id":"w","label":"","layers":[{"blocks":[{"block_id":"b"}]}]}]}`,
		`{"revision":1,"session_id":"s","windows":[]}`,
		`{"revision":1,"session_id":"s"}`,
		`{"session_id":"s","windows":[]}`,
		`{"revision":null,"session_id":"s","windows":[]}`,
		`{"revision":1,"session_id":"s","windows":[{"window_id":"w"}]}`,
		`{"revision":1,"session_id":"s","windows":[{"window_id":"w","layers":[{}]}]}`,
		`{"revision":1,"session_id":"s","windows":[{"window_id":"w","layers":[{"blocks":[{}]}]}]}`,
		`{"Revision":1,"SESSION_ID":"s","Windows":[]}`,
		`{"revision":"1","session_id":"s","windows":[]}`,
		`[]`,
		`null`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		sentinel := SessionView{Revision: -7, SessionID: "before", Windows: []ViewWindow{{WindowID: "kept"}}}
		v := sentinel
		if err := json.Unmarshal(data, &v); err != nil {
			if !reflect.DeepEqual(v, sentinel) {
				t.Fatalf("decode(%q) は失敗 (%v) したのに値を %+v に変えた", data, err, v)
			}
			return
		}
		var generic any
		if err := json.Unmarshal(data, &generic); err != nil {
			t.Fatalf("decode(%q) は成功したが JSON として読めない: %v", data, err)
		}
		if reflect.DeepEqual(v, sentinel) && generic == nil {
			return // null は decode 先に触れない (encoding/json の約束)。
		}
		top, ok := generic.(map[string]any)
		if !ok {
			t.Fatalf("decode(%q) が object でない入力で成功した", data)
		}
		requireKeys(t, data, "", top, "revision", "session_id", "windows")
		for _, w := range field(top, "windows").([]any) {
			wm := asObject(t, data, "windows[]", w)
			requireKeys(t, data, "windows[]", wm, "window_id", "layers")
			for _, l := range field(wm, "layers").([]any) {
				lm := asObject(t, data, "layers[]", l)
				requireKeys(t, data, "layers[]", lm, "blocks")
				for _, b := range field(lm, "blocks").([]any) {
					requireKeys(t, data, "blocks[]", asObject(t, data, "blocks[]", b), "block_id")
				}
			}
		}
	})
}

// field は encoding/json と同じく、完全一致を優先し、無ければ大文字小文字を無視して最後に現れたキーの値を返す。
// object の中のキーの順は map では失われるので、大文字小文字だけが違う重複キーの入力は呼び手が見分けない。
func field(m map[string]any, key string) any {
	if v, ok := m[key]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return nil
}

func requireKeys(t *testing.T, data []byte, at string, m map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if field(m, k) == nil {
			t.Fatalf("decode(%q) が %s%s の無い (か null の) 入力で成功した", data, at, k)
		}
	}
}

func asObject(t *testing.T, data []byte, at string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("decode(%q) が %s に object でない値 %v を持つ入力で成功した", data, at, v)
	}
	return m
}
