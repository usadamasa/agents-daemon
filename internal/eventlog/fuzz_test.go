package eventlog

// events.log の 1 件の書式が、どの値でも 1 行に収まり、引用を解くと元の key=value に戻ることを go の fuzz で確かめる。

import (
	"strconv"
	"strings"
	"testing"
)

// decodeLine は format の出力を、空白で区切った出来事と key=value の列に戻す。`"` で始まる値は Go の引用として読む。
// 読めなければ ok=false。
func decodeLine(line string) (event string, fields []field, ok bool) {
	event, rest, _ := strings.Cut(line, " ")
	for rest != "" {
		key, after, found := strings.Cut(rest, "=")
		if !found {
			return "", nil, false
		}
		var value string
		if strings.HasPrefix(after, `"`) {
			quoted, err := strconv.QuotedPrefix(after)
			if err != nil {
				return "", nil, false
			}
			value, err = strconv.Unquote(quoted)
			if err != nil {
				return "", nil, false
			}
			after = after[len(quoted):]
		} else {
			value, after, _ = strings.Cut(after, " ")
			after = " " + after
			if value == "" {
				return "", nil, false
			}
		}
		fields = append(fields, field{key: key, value: value})
		if after == "" || after == " " {
			break
		}
		if !strings.HasPrefix(after, " ") {
			return "", nil, false
		}
		rest = after[1:]
	}
	return event, fields, true
}

// parseFields が受けた key=value を format で 1 行にすると、改行を含まず、空白で区切って引用を解くと
// 同じ出来事と同じ key=value の列に戻る。
func FuzzFormat_引用を解くと元のkey_valueに戻る(f *testing.F) {
	for _, seed := range [][3]string{
		{"park.add", "memo=abc", "reason=exit 1"},
		{"tell", "x=a=b", `q="quoted"`},
		{"ingest-task", "reason=", "tab=a\tb"},
		{"mod.notice", "r=line1\nline2", "u=日本語 の値"},
		{"focus", "v=\x7f\x00", `b=back\slash`},
		{"park.hand", "x=\xff\xfe", "y= lead"},
	} {
		f.Add(seed[0], seed[1], seed[2])
	}
	f.Fuzz(func(t *testing.T, event, arg1, arg2 string) {
		if !validEvent(event) {
			return
		}
		fields, err := parseFields([]string{arg1, arg2})
		if err != nil {
			return
		}
		line := format(event, fields)
		if strings.ContainsAny(line, "\n\r") {
			t.Fatalf("format(%q, %q) = %q が 1 行に収まらない", event, fields, line)
		}
		gotEvent, gotFields, ok := decodeLine(line)
		if !ok {
			t.Fatalf("format(%q, %q) = %q を読み戻せない", event, fields, line)
		}
		if gotEvent != event || len(gotFields) != len(fields) {
			t.Fatalf("format(%q, %q) = %q を読むと %q %q", event, fields, line, gotEvent, gotFields)
		}
		for i := range fields {
			if gotFields[i] != fields[i] {
				t.Fatalf("format(%q, %q) = %q の %d 件目が %q に戻る", event, fields, line, i, gotFields[i])
			}
		}
	})
}
