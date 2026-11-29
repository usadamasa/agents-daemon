package refpoll

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/refstate"
)

// decodeView は任意のバイト列で panic せず、読めたときの語は写しの語の集合に収まる。段 (PR) を持つのは open の PR
// だけ。
func FuzzDecodeView_任意のJSONでpanicせず語は決まった集合(f *testing.F) {
	for _, s := range []string{
		``, `{`, `null`, `[]`, `{"state":"OPEN"}`, `{"state":"MERGED"}`, `{"state":"CLOSED","stateReason":"NOT_PLANNED"}`,
		`{"state":"OPEN","statusCheckRollup":null}`, `{"state":"OPEN","statusCheckRollup":[{}]}`,
		`{"state":"OPEN","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS","startedAt":"x"}]}`,
		`{"state":"OPEN","statusCheckRollup":[{"state":"PENDING"},{"state":"SUCCESS"}],"mergeable":"CONFLICTING"}`,
		`{"STATE":"OPEN","isDraft":"yes"}`, `{"state":1}`, `{"state":"OPEN","state":"MERGED"}`,
	} {
		f.Add(true, []byte(s))
		f.Add(false, []byte(s))
	}
	f.Fuzz(func(t *testing.T, isPR bool, data []byte) {
		sub := "issue"
		if isPR {
			sub = "pr"
		}
		got, err := decodeView(sub, data)
		if err != nil {
			if got != (Remote{}) {
				t.Fatalf("decodeView(%s, %q) = (%+v, %v), want error のときはゼロ値", sub, data, got, err)
			}
			return
		}
		if !slices.Contains(propStates, got.State) {
			t.Fatalf("decodeView(%s, %q).State = %q, want 写しの語", sub, data, got.State)
		}
		if (!isPR || got.State != refstate.StateOpen) && got.PR != (refstate.PR{}) {
			t.Fatalf("decodeView(%s, %q).PR = %+v, want open の PR でなければゼロ値", sub, data, got.PR)
		}
		vocab := map[string][]string{
			"CI":     {"", refstate.CIFailing, refstate.CIRunning, refstate.CIPassing},
			"Review": {"", refstate.ReviewRequired, refstate.ReviewChangesRequested, refstate.ReviewApproved},
			"Merge":  {"", refstate.MergeConflicting, refstate.MergeBehind, refstate.MergeClean},
		}
		for field, v := range map[string]string{"CI": got.PR.CI, "Review": got.PR.Review, "Merge": got.PR.Merge} {
			if !slices.Contains(vocab[field], v) {
				t.Fatalf("decodeView(%s, %q).PR.%s = %q, want %v のどれか", sub, data, field, v, vocab[field])
			}
		}
	})
}

// passingWords は gh の check の結果のうち通過とみなす語。
var passingWords = []string{"SUCCESS", "NEUTRAL", "SKIPPED"}

// checkRow は check の行 1 つを、gh の 2 つの形 (CheckRun の完了と実行中、StatusContext) のどれかで作る。
// 結果の語は、完了した CheckRun は conclusion、実行中の CheckRun は status、StatusContext は state に入る。
func checkRow(shape uint8, word, name string) map[string]any {
	switch shape % 3 {
	case 0:
		return map[string]any{"workflowName": "w", "name": name, "status": "COMPLETED", "conclusion": word}
	case 1:
		if word == "COMPLETED" {
			word = "COMPLETED_X"
		}
		return map[string]any{"workflowName": "w", "name": name, "status": word}
	}
	return map[string]any{"context": name, "state": word}
}

// gh の JSON の語のうち知らないものは、通過、マージ可、承認、済んだ状態のどれにも倒さない。state が OPEN / MERGED /
// CLOSED のどれでもなければ error。CI が通過になるのは、どの check の結果の語も通過の語のときだけ。マージ可は
// mergeStateStatus が CLEAN で衝突が無いときだけ、承認は reviewDecision が APPROVED のときだけ。
func FuzzDecodeView_知らない語を通過や完了に倒さない(f *testing.F) {
	type seed struct {
		isPR                                    bool
		state, reason, mergeable, merge, review string
		draft                                   bool
		w1                                      string
		s1                                      uint8
		w2                                      string
		s2                                      uint8
		rows                                    uint8
	}
	for _, s := range []seed{
		{true, "OPEN", "", "MERGEABLE", "CLEAN", "APPROVED", false, "SUCCESS", 0, "SKIPPED", 2, 2},
		{true, "OPEN", "", "UNKNOWN", "UNKNOWN", "", true, "EXPECTED", 2, "SUCCESS", 0, 2},
		{true, "OPEN", "", "", "clean", "approved", false, "success", 0, "", 0, 1},
		{true, "OPEN", "", "", "", "", false, "", 2, "", 0, 1},
		{true, "OPEN", "", "", "HAS_HOOKS", "", false, "QUEUED", 1, "", 0, 1},
		{true, "OPEN", "", "", "", "", false, "STALE", 0, "", 0, 1},
		{true, "OPEN", "", "", "", "", false, "PENDING", 2, "NEUTRAL", 2, 2},
		{true, "open", "", "", "", "", false, "SUCCESS", 0, "", 0, 1},
		{true, "DRAFT", "", "", "", "", false, "", 0, "", 0, 0},
		{true, "CLOSED", "", "", "", "", false, "", 0, "", 0, 0},
		{false, "CLOSED", "NOT_PLANNED", "", "", "", false, "", 0, "", 0, 0},
		{false, "CLOSED", "REOPENED", "", "", "", false, "", 0, "", 0, 0},
		{false, "MERGED", "", "", "", "", false, "", 0, "", 0, 0},
		{false, "", "", "", "", "", false, "", 0, "", 0, 0},
	} {
		f.Add(s.isPR, s.state, s.reason, s.mergeable, s.merge, s.review, s.draft, s.w1, s.s1, s.w2, s.s2, s.rows)
	}
	f.Fuzz(func(t *testing.T, isPR bool, state, reason, mergeable, merge, review string, draft bool, w1 string, s1 uint8, w2 string, s2 uint8, rows uint8) {
		sub := "issue"
		if isPR {
			sub = "pr"
		}
		words := []string{w1, w2}[:rows%3]
		var rollup []map[string]any
		for i, w := range words {
			rollup = append(rollup, checkRow([]uint8{s1, s2}[i], w, []string{"a", "b"}[i]))
		}
		data, err := json.Marshal(map[string]any{
			"state": state, "stateReason": reason, "title": "t", "headRefName": "h", "isDraft": draft,
			"statusCheckRollup": rollup, "reviewDecision": review, "mergeStateStatus": merge, "mergeable": mergeable,
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeView(sub, data)
		if !slices.Contains([]string{"OPEN", "MERGED", "CLOSED"}, state) {
			if err == nil {
				t.Fatalf("decodeView(%s, %s) = %+v, want 知らない state %q は error", sub, data, got, state)
			}
			return
		}
		if err != nil {
			return
		}
		switch got.State {
		case refstate.StateMerged:
			if !isPR || state != "MERGED" {
				t.Fatalf("decodeView(%s, %s).State = merged, want MERGED の PR だけ", sub, data)
			}
		case refstate.StateClosed:
			if isPR || state != "CLOSED" || reason == "NOT_PLANNED" || reason == "DUPLICATE" {
				t.Fatalf("decodeView(%s, %s).State = closed, want 取りやめの理由の無い閉じた issue だけ", sub, data)
			}
		case refstate.StateOpen:
			if state != "OPEN" {
				t.Fatalf("decodeView(%s, %s).State = open, want OPEN だけ", sub, data)
			}
		}
		if got.PR.CI == refstate.CIPassing {
			for _, w := range words {
				if !slices.Contains(passingWords, w) {
					t.Fatalf("decodeView(%s, %s).PR.CI = passing, want 結果の語 %q を含む rollup は通過にしない", sub, data, w)
				}
			}
		}
		if got.PR.CI != "" && len(words) == 0 {
			t.Fatalf("decodeView(%s, %s).PR.CI = %q, want check が無ければ空", sub, data, got.PR.CI)
		}
		if got.PR.Merge == refstate.MergeClean && (merge != "CLEAN" || mergeable == "CONFLICTING") {
			t.Fatalf("decodeView(%s, %s).PR.Merge = clean, want CLEAN で衝突の無いときだけ", sub, data)
		}
		if got.PR.Review == refstate.ReviewApproved && review != "APPROVED" {
			t.Fatalf("decodeView(%s, %s).PR.Review = approved, want APPROVED のときだけ", sub, data)
		}
	})
}
