package handed

import (
	"reflect"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// issue の宛先は参照と <owner>/<repo>#<番号> の表示名に解き、その issue が図に描かれているときだけノードを添える
// (#774)。repo の鍵は持たない (repo: の宛先と違い、絞り込みの先にならない)。
func TestResolver_To_issueの宛先(t *testing.T) {
	const issue = "issue:usadamasa/agents-daemon#774"
	to := parking.ToIssue("usadamasa/agents-daemon#774")
	row := func(string) (string, string) {
		t.Errorf("issue の宛先で repo を引いた")
		return "", ""
	}

	undrawn := NewResolver(nil, nil, nil, row).To(to)
	if want := (protocol.HandedTo{Ref: issue, Issue: issue, Label: "usadamasa/agents-daemon#774"}); !reflect.DeepEqual(undrawn, want) {
		t.Errorf("図に無い issue の宛先 = %+v, want %+v", undrawn, want)
	}
	drawn := NewResolver(nil, []protocol.GraphNode{{Key: issue}}, nil, row).To(to)
	if want := (protocol.HandedTo{Ref: issue, Node: issue, Issue: issue, Label: "usadamasa/agents-daemon#774"}); !reflect.DeepEqual(drawn, want) {
		t.Errorf("図にある issue の宛先 = %+v, want %+v", drawn, want)
	}
	// 同じ番号の PR のノードは issue の宛先のノードにしない。
	pr := NewResolver(nil, []protocol.GraphNode{{Key: "pr:usadamasa/agents-daemon#774"}}, nil, row).To(to)
	if pr.Node != "" {
		t.Errorf("PR のノードを宛先にした: %+v", pr)
	}
}
