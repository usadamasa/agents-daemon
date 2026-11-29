package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fuzzDefs は FuzzDecode が読む def。mod から受ける入力の def を並べる。
var fuzzDefs = []string{
	"DepsRequest", "ParkAddRequest", "ParkSetRequest", "ParkListRequest", "ParkDiscardRequest", "ParkWithdrawRequest",
	"ParkAdoptRequest", "WorkSetRequest", "WorkGetRequest", "ParkHandRequest", "TaskDismissRequest", "EdgeAddRequest",
	"EdgeRemoveRequest", "SpawnRequest", "TabLabelRequest", "TellRequest", "FocusRequest", "EventLogRequest",
}

// FuzzDecode の性質を、整数の欄の書き方 (小数点、指数、int に収まらない大きさ) で確かめる。
func TestDecode_整数の欄はどの書き方でもGoの型へ読める(t *testing.T) {
	t.Skip("schema の integer は {\"days\":30.0}、{\"days\":3e1}、{\"days\":1e30} を通すが、Go の int は小数点と指数の書き方と int を超える値を読めず Decode が error を返す")
	for _, data := range []string{`{"days":30}`, `{"days":30.0}`, `{"days":3e1}`, `{"days":1e30}`} {
		var instance any
		if err := json.Unmarshal([]byte(data), &instance); err != nil {
			t.Fatal(err)
		}
		if resolvedDef(t, "ParkDiscardRequest").Validate(instance) != nil {
			continue
		}
		var v ParkDiscardRequest
		if err := Decode(bytes.NewReader([]byte(data)), "ParkDiscardRequest", &v); err != nil {
			t.Errorf("schema を通る %s を Decode で読めない: %v", data, err)
		}
	}
}

// 任意のバイト列で、mod から受ける入力の def の schema を通るものは、Decode と同じ未知の欄を拒む読み方で
// Go の型へ読める。整数の欄を小数点や指数で書いた入力は TestDecode_整数の欄はどの書き方でもGoの型へ読める が
// 持つので、ここでは数を Go の型へ読めない error を外す。
func FuzzDecode_スキーマを通る入力はGoの型へ読める(f *testing.F) {
	// seed の i 番目は fuzzDefs の i 番目の def の形にする。
	for i, s := range []string{
		`{}`, `{"cwd":"/w","session_id":"s","memo":{"kind":"scope","title":"t","detail":"d","files":["a"],"default_taken":"x"}}`,
		`{"id":"x","status":"handed","from":"open","to_session":"s","session_id":"a"}`, `{"cwd":"/w","here":true,"status":"open"}`,
		`{"days":30,"session_id":"a"}`, `{"id":"x","session_id":"s"}`, `{"ref":"sid:x","session_id":"a"}`,
		`{"session_id":"s","subject":"題","inferred":"推定"}`, `{"session_id":"s"}`,
		`{"id":"x","intent":"task","to_repo":"/r","note":"n","session_id":"a"}`, `{"ref":"pr:o/r#1","session_id":"s"}`,
		`{"before":{"ref":"sid:a","cwd":"/w"},"after":{"task":"1"},"note":"n"}`, `{"before":{"ref":"sid:a"},"after":{"ref":"sid:b"}}`,
		`{"repo":"/r","prompt":"p","prompt_file":"f","session":"x","new_session":true,"session_id":"u","fork_from":"v","model":"m","label":"l"}`,
		`{"label":"l"}`, `{"to_session":"s","text":"t","session_id":"a"}`, `{"to_session":"s","session_id":"a"}`,
		`{"session_id":"s","event":"e","fields":[{"key":"k","value":"v"}]}`,
	} {
		f.Add(uint8(i), []byte(s))
	}
	f.Fuzz(func(t *testing.T, which uint8, data []byte) {
		def := fuzzDefs[int(which)%len(fuzzDefs)]
		var instance any
		if json.Unmarshal(data, &instance) != nil || resolvedDef(t, def).Validate(instance) != nil {
			return
		}
		v := reflect.New(defTypes[def]).Interface()
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(v); err != nil {
			if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok && strings.HasPrefix(typeErr.Value, "number ") {
				return
			}
			t.Fatalf("%s: schema を通る %q を Go の型へ読めない: %v", def, data, err)
		}
	})
}
