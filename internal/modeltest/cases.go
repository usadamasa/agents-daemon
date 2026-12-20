package modeltest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Case は、状態を持たない決め方の入力 1 つと、モデルの答え。
type Case struct {
	Input  State
	Answer string
}

// GenerateCases は dir の <module>.tla を <module>.cfg で TLC に掛け、書き出された case を入力の順に重複なく返す。
func GenerateCases(dir, module string) ([]Case, error) {
	out, err := runTLC(dir, module)
	if err != nil {
		return nil, err
	}
	return parseCases(out)
}

func parseCases(out string) ([]Case, error) {
	byInput := map[string]Case{}
	for line := range strings.Lines(out) {
		f := splitLine(line)
		if f[0] != "case" {
			continue
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("書き出しの行を読めない: %s", line)
		}
		c := Case{Input: parseState(f[1]), Answer: f[2]}
		key := c.Input.String()
		// 同じ入力の答えが割れるなら、入力に要る欄が落ちている。
		if prev, ok := byInput[key]; ok && prev.Answer != c.Answer {
			return nil, fmt.Errorf("%s の答えが 2 つある: %s と %s", key, prev.Answer, c.Answer)
		}
		byInput[key] = c
	}
	if len(byInput) == 0 {
		return nil, fmt.Errorf("モデルの書き出しに case が無い:\n%s", out)
	}
	return slices.SortedFunc(maps.Values(byInput), func(a, b Case) int {
		return cmp.Compare(a.Input.String(), b.Input.String())
	}), nil
}

// EncodeCases は Go でない実装のテストが読む JSON にする。fields は入力の欄の名前、cases の行はその順の値と、最後に答え。
func EncodeCases(cases []Case) ([]byte, error) {
	fields := slices.Sorted(maps.Keys(cases[0].Input))
	head, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	rows := make([][]byte, len(cases))
	for i, c := range cases {
		row := make([]string, 0, len(fields)+1)
		for _, f := range fields {
			row = append(row, c.Input[f])
		}
		if rows[i], err = json.Marshal(append(row, c.Answer)); err != nil {
			return nil, err
		}
	}
	return fmt.Appendf(nil, "{\"fields\":%s,\"cases\":[\n%s\n]}\n", head, bytes.Join(rows, []byte(",\n"))), nil
}
