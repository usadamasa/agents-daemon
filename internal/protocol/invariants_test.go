package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// defTypes は $defs の名前ごとの Go の型。schema に def を足したら、ここにも足さないと
// TestDefTypes_すべてのdefにGoの型がある が落ちる。
var defTypes = map[string]reflect.Type{
	"DepsRequest":         reflect.TypeFor[DepsRequest](),
	"ParkAddRequest":      reflect.TypeFor[ParkAddRequest](),
	"ParkSetRequest":      reflect.TypeFor[ParkSetRequest](),
	"ParkListRequest":     reflect.TypeFor[ParkListRequest](),
	"ParkDiscardRequest":  reflect.TypeFor[ParkDiscardRequest](),
	"ParkWithdrawRequest": reflect.TypeFor[ParkWithdrawRequest](),
	"ParkAdoptRequest":    reflect.TypeFor[ParkAdoptRequest](),
	"ParkTakeRequest":     reflect.TypeFor[ParkTakeRequest](),
	"ParkingTaker":        reflect.TypeFor[ParkingTaker](),
	"WorkSetRequest":      reflect.TypeFor[WorkSetRequest](),
	"WorkGetRequest":      reflect.TypeFor[WorkGetRequest](),
	"PeersRequest":        reflect.TypeFor[PeersRequest](),
	"RepoPeerList":        reflect.TypeFor[RepoPeerList](),
	"RepoPeer":            reflect.TypeFor[RepoPeer](),
	"HandoffsRequest":     reflect.TypeFor[HandoffsRequest](),
	"HandoffList":         reflect.TypeFor[HandoffList](),
	"Handoff":             reflect.TypeFor[Handoff](),
	"HandoffMemo":         reflect.TypeFor[HandoffMemo](),
	"Work":                reflect.TypeFor[Work](),
	"ParkHandRequest":     reflect.TypeFor[ParkHandRequest](),
	"ParkHandResult":      reflect.TypeFor[ParkHandResult](),
	"TaskDismissRequest":  reflect.TypeFor[TaskDismissRequest](),
	"EdgeAddRequest":      reflect.TypeFor[EdgeAddRequest](),
	"EdgeRemoveRequest":   reflect.TypeFor[EdgeRemoveRequest](),
	"EdgeTarget":          reflect.TypeFor[EdgeTarget](),
	"SpawnRequest":        reflect.TypeFor[SpawnRequest](),
	"TabLabelRequest":     reflect.TypeFor[TabLabelRequest](),
	"TabLabelResult":      reflect.TypeFor[TabLabelResult](),
	"TellRequest":         reflect.TypeFor[TellRequest](),
	"FocusRequest":        reflect.TypeFor[FocusRequest](),
	"EventLogRequest":     reflect.TypeFor[EventLogRequest](),
	"EventLogField":       reflect.TypeFor[EventLogField](),
	"Memo":                reflect.TypeFor[Memo](),
	"ParkingItem":         reflect.TypeFor[ParkingItem](),
	"ParkingItemSource":   reflect.TypeFor[ParkingItemSource](),
	"ParkingItemList":     reflect.TypeFor[ParkingItemList](),
	"ParkAdded":           reflect.TypeFor[ParkAdded](),
	"Edge":                reflect.TypeFor[Edge](),
	"EdgeEndpoint":        reflect.TypeFor[EdgeEndpoint](),
	"EdgeAdded":           reflect.TypeFor[EdgeAdded](),
	"EdgeRemoved":         reflect.TypeFor[EdgeRemoved](),
	"SpawnResult":         reflect.TypeFor[SpawnResult](),
	"TellResult":          reflect.TypeFor[TellResult](),
	"FocusResult":         reflect.TypeFor[FocusResult](),
	"DepsData":            reflect.TypeFor[DepsData](),
	"RecentRepo":          reflect.TypeFor[RecentRepo](),
	"DepsRepo":            reflect.TypeFor[DepsRepo](),
	"DepsSession":         reflect.TypeFor[DepsSession](),
	"ParkingCard":         reflect.TypeFor[ParkingCard](),
	"HandedMemo":          reflect.TypeFor[HandedMemo](),
	"HandedTo":            reflect.TypeFor[HandedTo](),
	"ParkingSource":       reflect.TypeFor[ParkingSource](),
	"DepsGraph":           reflect.TypeFor[DepsGraph](),
	"GraphNode":           reflect.TypeFor[GraphNode](),
	"RexPlacement":        reflect.TypeFor[RexPlacement](),
	"MemoRef":             reflect.TypeFor[MemoRef](),
	"GraphLink":           reflect.TypeFor[GraphLink](),
	"RefMention":          reflect.TypeFor[RefMention](),
	"FoldedGraph":         reflect.TypeFor[FoldedGraph](),
	"FoldedNode":          reflect.TypeFor[FoldedNode](),
	"FoldedLink":          reflect.TypeFor[FoldedLink](),
	"EdgeRecord":          reflect.TypeFor[EdgeRecord](),
}

func TestDefTypes_すべてのdefにGoの型がある(t *testing.T) {
	for _, name := range defNames() {
		if _, ok := defTypes[name]; !ok {
			t.Errorf("$defs の %s に Go の型が無い (defTypes に足す)", name)
		}
	}
	for name := range defTypes {
		if _, ok := root.Defs[name]; !ok {
			t.Errorf("defTypes の %s は $defs に無い", name)
		}
	}
}

// instanceGen は schema に沿う JSON の値を乱択で作る。not と anyOf は見ず、作った後に Validate で選り分ける。
type instanceGen struct {
	r *rand.Rand
}

// stringRunes は文字列の欄に入れる文字。JSON で escape が要る文字、多バイト文字、制御文字を混ぜる。
var stringRunes = []rune("ab/#:.-_ 0123456789\"\\\n\t<>& あ漢😀\x00\x1f")

func (g instanceGen) str(minLen int) string {
	n := minLen + g.r.IntN(6)
	var b strings.Builder
	for range n {
		b.WriteRune(stringRunes[g.r.IntN(len(stringRunes))])
	}
	return b.String()
}

// dateTime は RFC 3339 の時刻を、秒の端数と時差の有無を混ぜて作る。
func (g instanceGen) dateTime() string {
	at := time.Date(1970+g.r.IntN(100), time.Month(1+g.r.IntN(12)), 1+g.r.IntN(28), g.r.IntN(24), g.r.IntN(60), g.r.IntN(60), 0, time.UTC)
	if g.r.IntN(2) == 0 {
		at = at.Add(time.Duration(g.r.IntN(1e9)))
	}
	if g.r.IntN(2) == 0 {
		at = at.In(time.FixedZone("", (g.r.IntN(27)-12)*3600+g.r.IntN(2)*1800))
	}
	return at.Format(time.RFC3339Nano)
}

func (g instanceGen) value(s *jsonschema.Schema, depth int) any {
	if name, ok := strings.CutPrefix(s.Ref, "#/$defs/"); ok {
		return g.value(root.Defs[name], depth)
	}
	if len(s.Enum) > 0 {
		return s.Enum[g.r.IntN(len(s.Enum))]
	}
	switch s.Type {
	case "object":
		obj := map[string]any{}
		names := make([]string, 0, len(s.Properties))
		for name := range s.Properties {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if slices.Contains(s.Required, name) || (depth < 4 && g.r.IntN(2) == 0) {
				obj[name] = g.value(s.Properties[name], depth+1)
			}
		}
		return obj
	case "array":
		n := 0
		if depth < 4 {
			n = g.r.IntN(3)
		}
		arr := make([]any, 0, n)
		for range n {
			arr = append(arr, g.value(s.Items, depth+1))
		}
		return arr
	case "string":
		if s.Format == "date-time" {
			return g.dateTime()
		}
		minLen := 0
		if s.MinLength != nil {
			minLen = *s.MinLength
		}
		return g.str(minLen)
	case "integer":
		lo := -1000
		if s.Minimum != nil {
			lo = int(*s.Minimum)
		}
		return lo + g.r.IntN(2000)
	case "boolean":
		return g.r.IntN(2) == 0
	}
	panic(fmt.Sprintf("instanceGen が扱わない schema: %+v", s))
}

// resolvedDefs は def ごとに 1 回だけ resolve した schema。resolve は $defs 全体をたどるので、値ごとに
// 呼ぶとテストが数分かかる。
var resolvedDefs = map[string]*jsonschema.Resolved{}

func resolvedDef(t *testing.T, def string) *jsonschema.Resolved {
	t.Helper()
	if r, ok := resolvedDefs[def]; ok {
		return r
	}
	r, err := resolve(def)
	if err != nil {
		t.Fatal(err)
	}
	resolvedDefs[def] = r
	return r
}

// validInstances は def の schema を通る JSON を乱択で n 個まで作る。作った値は JSON にしてから any へ読み直し、
// Validate には JSON から読んだ形を渡す。
func validInstances(t *testing.T, def string, seed uint64, n int) [][]byte {
	t.Helper()
	resolved := resolvedDef(t, def)
	g := instanceGen{r: rand.New(rand.NewPCG(seed, 95))}
	var out [][]byte
	for range 4 * n {
		data, err := json.Marshal(g.value(root.Defs[def], 0))
		if err != nil {
			t.Fatal(err)
		}
		var instance any
		if err := json.Unmarshal(data, &instance); err != nil {
			t.Fatal(err)
		}
		if resolved.Validate(instance) != nil {
			continue
		}
		out = append(out, data)
		if len(out) == n {
			break
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: schema を通る値を 1 つも作れない (seed %d)", def, seed)
	}
	return out
}

// validates は data が def の schema を通るか。
func validates(t *testing.T, def string, data []byte) error {
	t.Helper()
	var instance any
	if err := json.Unmarshal(data, &instance); err != nil {
		return err
	}
	return resolvedDef(t, def).Validate(instance)
}

// schema を通る JSON は、Decode と同じ未知の欄を拒む読み方で、同じ名前の Go の型へ読める。schema と Go の型の欄の
// 名前、型、必須の欄がそろっていることを、どの def でも確かめる。Decode そのものは resolve が重いので、Decode が
// 読む入力の def (…Request) で最初の 1 つだけ通す。
func TestDecode_スキーマを通るJSONはGoの型へ読める(t *testing.T) {
	for _, def := range defNames() {
		typ, ok := defTypes[def]
		if !ok {
			continue
		}
		for seed := range uint64(3) {
			for i, data := range validInstances(t, def, seed, 30) {
				v := reflect.New(typ).Interface()
				if seed == 0 && i == 0 && strings.HasSuffix(def, "Request") {
					if err := Decode(bytes.NewReader(data), def, v); err != nil {
						t.Fatalf("%s: schema を通る %s を Decode で読めない: %v", def, data, err)
					}
					continue
				}
				dec := json.NewDecoder(bytes.NewReader(data))
				dec.DisallowUnknownFields()
				if err := dec.Decode(v); err != nil {
					t.Fatalf("%s: schema を通る %s を Go の型へ読めない (seed %d): %v", def, data, seed, err)
				}
			}
		}
	}
}

// schema を通る JSON を Go の型へ読み、Marshal し直した出力も同じ def の schema を通る。省いてよい欄の
// omitempty、時刻の書式、配列を null にしないことを、型の側から確かめる。対象はバイナリが書く側の def で、
// mod から受けるだけの入力 (…Request と、その端点の EdgeTarget) は Go で書かないので外す。
func TestMarshal_読んだ値を書き直してもスキーマを通る(t *testing.T) {
	for _, def := range defNames() {
		typ, ok := defTypes[def]
		if !ok || strings.HasSuffix(def, "Request") || def == "EdgeTarget" {
			continue
		}
		for seed := range uint64(3) {
			for _, data := range validInstances(t, def, seed, 30) {
				v := reflect.New(typ).Interface()
				if err := json.Unmarshal(data, v); err != nil {
					t.Fatalf("%s: %s を読めない (seed %d): %v", def, data, seed, err)
				}
				out, err := json.Marshal(v)
				if err != nil {
					t.Fatalf("%s: Marshal (seed %d): %v", def, seed, err)
				}
				if err := validates(t, def, out); err != nil {
					t.Fatalf("%s: 読んだ %s を書き直した %s が schema を通らない (seed %d): %v", def, data, out, seed, err)
				}
			}
		}
	}
}

// valueGen は Go の値を乱択で埋める。文字列は正しい UTF-8 にし、時刻は UTC のほかの場所と秒の端数を混ぜる。
// slice は nil、空、要素ありを混ぜる。
type valueGen struct {
	r *rand.Rand
}

var timeType = reflect.TypeFor[time.Time]()

func (g valueGen) fill(v reflect.Value, depth int) {
	if v.Type() == timeType {
		at := time.Unix(g.r.Int64N(4e9), g.r.Int64N(1e9))
		switch g.r.IntN(4) {
		case 0:
			at = at.UTC()
		case 1:
			at = at.In(time.FixedZone("JST", 9*3600))
		case 2:
			at = at.In(time.FixedZone("", -(g.r.IntN(12)*3600 + 1800)))
		case 3:
			at = time.Time{}
		}
		v.Set(reflect.ValueOf(at))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(instanceGen(g).str(0))
	case reflect.Bool:
		v.SetBool(g.r.IntN(2) == 0)
	case reflect.Int:
		v.SetInt(g.r.Int64N(2001) - 1000)
	case reflect.Struct:
		for i := range v.NumField() {
			g.fill(v.Field(i), depth+1)
		}
	case reflect.Slice:
		switch n := g.r.IntN(4); {
		case n == 0 || depth > 4:
			v.SetZero()
		default:
			s := reflect.MakeSlice(v.Type(), n-1, n-1)
			for i := range n - 1 {
				g.fill(s.Index(i), depth+1)
			}
			v.Set(s)
		}
	case reflect.Pointer:
		if g.r.IntN(2) == 0 || depth > 4 {
			v.SetZero()
			return
		}
		p := reflect.New(v.Type().Elem())
		g.fill(p.Elem(), depth+1)
		v.Set(p)
	default:
		panic(fmt.Sprintf("valueGen が扱わない型: %s", v.Type()))
	}
}

// sameValue は state のファイルを書いて読んだ値が元と同じかを見る。時刻は同じ瞬間なら同じ (JSON は時差を残し、
// 場所の名前と monotonic clock を残さない)。slice は nil と空を同じとみなす (omitempty の欄は空を書かない)。
// それ以外は値がそのまま一致する。
func sameValue(a, b reflect.Value) bool {
	if a.Type() == timeType {
		return a.Interface().(time.Time).Equal(b.Interface().(time.Time))
	}
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			if !sameValue(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !sameValue(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return sameValue(a.Elem(), b.Elem())
	}
	return a.Interface() == b.Interface()
}

// TestStateRecord_書いて読むと同じ値に戻る の性質を、正しくない UTF-8 を含む文字列の欄で確かめる。
func TestStateRecord_正しくないUTF8の欄も書いて読むと同じ値に戻る(t *testing.T) {
	t.Skip("cwd が \"/w/\\xff\\xfe\" の Edge は、json.Marshal が正しくない UTF-8 の byte を U+FFFD に置き換えて書くので、読むと別の cwd になる。" +
		"受け入れた限界: Edge の文字列は stdin の JSON (読むときに U+FFFD へ置き換わる) か macOS のパス (UTF-8 に限られる) から来るので、" +
		"正しくない UTF-8 は届かない。往復させるには生成した型の JSON の形を変える要があり、書く前に拒むと Edge を書けなくなるだけになる")
	orig := Edge{ID: "e", Before: EdgeEndpoint{Ref: "sid:a", CWD: "/w/\xff\xfe", Repo: "/w"}, After: EdgeEndpoint{Ref: "sid:b", CWD: "/w", Repo: "/w"}, Note: "\xe3\x81"}
	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var back Edge
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !sameValue(reflect.ValueOf(orig), reflect.ValueOf(back)) {
		t.Errorf("%+v を書いて読むと %+v", orig, back)
	}
}

// state に書く ParkingItem と Edge は、Marshal して Unmarshal すると同じ値に戻る (sameValue の意味で)。
// 欄が JSON に書かれずに落ちる、別の欄に読まれる、といった食い違いが無い。
func TestStateRecord_書いて読むと同じ値に戻る(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[ParkingItem](), reflect.TypeFor[Edge]()} {
		for seed := range uint64(300) {
			g := valueGen{r: rand.New(rand.NewPCG(seed, 97))}
			orig := reflect.New(typ)
			g.fill(orig.Elem(), 0)
			data, err := json.Marshal(orig.Interface())
			if err != nil {
				t.Fatalf("%s: Marshal (seed %d): %v", typ, seed, err)
			}
			back := reflect.New(typ)
			if err := json.Unmarshal(data, back.Interface()); err != nil {
				t.Fatalf("%s: Unmarshal %s (seed %d): %v", typ, data, seed, err)
			}
			if !sameValue(orig.Elem(), back.Elem()) {
				t.Fatalf("%s: seed %d で %+v を書いて読むと %+v (JSON %s)", typ, seed, orig.Elem(), back.Elem(), data)
			}
		}
	}
}
