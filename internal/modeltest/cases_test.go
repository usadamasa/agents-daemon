package modeltest

import "testing"

func TestEncodeCases_重複を除き入力の順に並べる(t *testing.T) {
	cases, err := parseCases(`TLC2 Version 2.19
"case;[n |-> 2, kind |-> \"ref\"];r1"
"case;[n |-> 1, kind |-> \"ref\"];\"nolink\""
"case;[n |-> 2, kind |-> \"ref\"];r1"
`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := EncodeCases(cases)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"fields":["kind","n"],"cases":[
["ref","1","nolink"],
["ref","2","r1"]
]}
`
	if string(got) != want {
		t.Errorf("EncodeCases() = %s, want %s", got, want)
	}
}

func TestParseCases_読めない書き出しはerror(t *testing.T) {
	for name, out := range map[string]string{
		"書き出しが無い": "TLC2 Version 2.19\n",
		"欄が足りない":  "\"case;[n |-> 0]\"\n",
		"答えが割れる":  "\"case;[n |-> 0];r1\"\n\"case;[n |-> 0];r2\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseCases(out); err == nil {
				t.Error("error = nil, want error")
			}
		})
	}
}
