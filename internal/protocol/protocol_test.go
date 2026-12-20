package protocol

import (
	"strings"
	"testing"
)

func TestDecodeReadsValidInput(t *testing.T) {
	var got Memo
	if err := Decode(strings.NewReader(`{"title":"t","files":["a"]}`), "Memo", &got); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.Title != "t" || len(got.Files) != 1 {
		t.Errorf("Decode = %+v", got)
	}
}

func TestDecodeRejectsInputOutsideSchema(t *testing.T) {
	cases := map[string]struct{ def, in string }{
		"空":          {"Memo", ``},
		"JSON でない":   {"Memo", `{`},
		"required":   {"Memo", `{"detail":"d"}`},
		"enum":       {"ParkListRequest", `{"status":"other"}`},
		"型":          {"Memo", `{"title":1}`},
		"知らない欄":      {"Memo", `{"title":"t","extra":1}`},
		"object でない": {"Memo", `[]`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var got any
			if err := Decode(strings.NewReader(c.in), c.def, &got); err == nil {
				t.Errorf("Decode(%q) は error を返さない", c.in)
			}
		})
	}
}

func TestDecodeRejectsUnknownDef(t *testing.T) {
	var got Memo
	if err := Decode(strings.NewReader(`{}`), "NoSuchDef", &got); err == nil {
		t.Error("無い def で error を返さない")
	}
}

func TestEveryDefResolves(t *testing.T) {
	for _, name := range defNames() {
		if _, err := resolve(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
