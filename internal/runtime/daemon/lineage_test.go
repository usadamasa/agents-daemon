package daemon

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/multiplexer/multiplexerfake"
)

// 起こした側と起こされた側の組は、子のセッションが台帳にある間は古くても housekeeping で消えず、子が台帳から
// 消えていれば Retention を過ぎたものが消える。
func TestHousekeep_系譜は子が台帳にある間は残す(t *testing.T) {
	now := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	const mother, live, gone = "s-mother", "s-live", "s-gone"
	client := &multiplexerfake.Client{
		PaneListFunc: func(context.Context) ([]multiplexer.Pane, error) {
			return []multiplexer.Pane{claudePaneWithSession("p1", live, multiplexer.AgentStatusIdle)}, nil
		},
	}
	r, statusPath := newTestRuntime(t, client, now)
	r.attachStateDir(filepath.Dir(statusPath))

	old := now.Add(-lineage.Retention - time.Hour)
	for _, child := range []string{live, gone} {
		if err := r.lineage.Put(lineage.Record{Parent: mother, Child: child, Via: lineage.ViaSpawn}, old); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := afero.ReadDir(r.fs, r.lineage.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := r.fs.Chtimes(filepath.Join(r.lineage.Dir, e.Name()), old, old); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := r.tick(context.Background(), now); err != nil {
		t.Fatalf("tick() error = %v", err)
	}
	r.housekeep("", now)

	recs, err := r.lineage.List()
	if err != nil {
		t.Fatal(err)
	}
	var children []string
	for _, rec := range recs {
		children = append(children, rec.Child)
	}
	if want := []string{live}; !slices.Equal(children, want) {
		t.Errorf("残った組の子 = %q, want %q", children, want)
	}
}
