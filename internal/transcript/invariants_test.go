package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tailSeeds = 80

// randomTranscriptLine は transcript の 1 行 (改行を含まない) を作る。会話の entry、isMeta / isSidechain の user、
// 会話でない type、壊れた行、空行を混ぜ、大きさは chunk (64 KiB) をまたぐものまで散らす。
func randomTranscriptLine(r *rand.Rand, n int) []byte {
	pad := strings.Repeat("x", padSize(r))
	switch r.IntN(7) {
	case 0:
		return nil
	case 1:
		return []byte(`{"type":"assistant","uuid":"broken-` + fmt.Sprint(n) + `","message":{"content":"` + pad)
	case 2:
		return mustLine(map[string]any{"type": "progress", "uuid": fmt.Sprint("p", n), "data": pad})
	case 3:
		return mustLine(map[string]any{"type": "user", "uuid": fmt.Sprint("meta", n), "isMeta": true, "message": map[string]any{"content": pad}})
	case 4:
		return mustLine(map[string]any{"type": "assistant", "uuid": fmt.Sprint("side", n), "isSidechain": true, "message": map[string]any{"content": pad}})
	default:
		typ := "user"
		if r.IntN(2) == 0 {
			typ = "assistant"
		}
		return mustLine(map[string]any{"type": typ, "uuid": fmt.Sprint("conv", n), "message": map[string]any{"content": pad}})
	}
}

// padSize は行の大きさを、短い行、chunk の大きさの近く、chunk の数倍に散らす。
func padSize(r *rand.Rand) int {
	switch r.IntN(4) {
	case 0:
		return r.IntN(64)
	case 1:
		return tailChunk - 200 + r.IntN(400)
	case 2:
		return r.IntN(3 * tailChunk)
	default:
		return r.IntN(4096)
	}
}

func mustLine(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// lastConversationOfWhole はファイル全体を先頭から行に分け、改行で終わる行だけを見て最後の会話の entry の uuid を返す。
func lastConversationOfWhole(data []byte) (string, bool) {
	var last string
	found := false
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break // 改行で終わらない行は書きかけ。
		}
		if e, ok := conversationEntry(data[:i]); ok {
			last, found = e.UUID, true
		}
		data = data[i+1:]
	}
	return last, found
}

// ReadTail は末尾から chunk ごとに遡って読むが、結果はファイル全体を先頭から読んで最後の会話の entry を取ったものと一致する。
// 行と chunk の境界がどこで重なっても変わらない。末尾に改行の無い行 (書きかけ) は、会話の entry の形でも読まない。
func TestReadTail_全体を読んだ結果とchunkの境界に依らず一致する(t *testing.T) {
	dir := t.TempDir()
	for seed := range tailSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), 53)) // #nosec G115 -- seed は非負
		var data []byte
		for i := range r.IntN(12) {
			data = append(data, randomTranscriptLine(r, i)...)
			data = append(data, '\n')
		}
		if r.IntN(2) == 0 {
			// 書きかけの末尾の行。会話の entry として完全な JSON でも、改行が無いので読まない。
			data = append(data, mustLine(map[string]any{"type": "assistant", "uuid": "partial", "message": map[string]any{"content": strings.Repeat("y", padSize(r))}})...)
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.jsonl", seed))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}

		wantUUID, wantOK := lastConversationOfWhole(data)
		got, ok, err := ReadTail(path)
		if err != nil {
			t.Fatalf("seed %d: ReadTail error = %v", seed, err)
		}
		if ok != wantOK || got.UUID != wantUUID {
			t.Fatalf("seed %d (size %d): ReadTail = (%q, %v), 全体を読んだ結果 = (%q, %v)", seed, len(data), got.UUID, ok, wantUUID, wantOK)
		}
		if ok && got.UUID == "partial" {
			t.Fatalf("seed %d: 改行の無い末尾の行を読んだ", seed)
		}
	}
}
