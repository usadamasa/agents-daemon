package lineage

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

const (
	mother = "0a000000-0000-4000-8000-000000000001"
	childA = "0a000000-0000-4000-8000-00000000000a"
	childB = "0a000000-0000-4000-8000-00000000000b"
	grand  = "0a000000-0000-4000-8000-00000000000c"
	other  = "0a000000-0000-4000-8000-00000000000d"
)

var t0 = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func memStore() Store {
	return NewFS(statefsmem.New(), "/state")
}

func put(t *testing.T, s Store, rec Record, at time.Time) {
	t.Helper()
	if err := s.Put(rec, at); err != nil {
		t.Fatalf("Put(%+v) error = %v", rec, err)
	}
}

func list(t *testing.T, s Store) []Record {
	t.Helper()
	recs, err := s.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	return recs
}

// 書いた組は List に書いた順で出る。同じ組を書き直しても 1 つのままで、同じ子でも親が違えば別の組になる。
func TestStore_PutList(t *testing.T) {
	s := memStore()
	put(t, s, Record{Parent: mother, Child: childA, Via: ViaSpawn}, t0)
	put(t, s, Record{Parent: mother, Child: childB, Via: ViaHand, Memo: "m1"}, t0.Add(time.Minute))
	put(t, s, Record{Parent: mother, Child: childA, Via: ViaSpawn}, t0.Add(2*time.Minute))
	put(t, s, Record{Parent: other, Child: childB, Via: ViaHand, Memo: "m2"}, t0.Add(3*time.Minute))

	want := []Record{
		{Parent: mother, Child: childB, Via: ViaHand, Memo: "m1", CreatedAt: t0.Add(time.Minute)},
		{Parent: mother, Child: childA, Via: ViaSpawn, CreatedAt: t0.Add(2 * time.Minute)},
		{Parent: other, Child: childB, Via: ViaHand, Memo: "m2", CreatedAt: t0.Add(3 * time.Minute)},
	}
	if got := list(t, s); !slices.Equal(got, want) {
		t.Errorf("List() = %+v\nwant %+v", got, want)
	}
}

// 起こした側のセッションが無い (アプリから人が起こした) 組も、親を空にして書ける。
func TestStore_Put_親の無い組(t *testing.T) {
	s := memStore()
	put(t, s, Record{Child: childA, Via: ViaSpawn}, t0)
	want := []Record{{Child: childA, Via: ViaSpawn, CreatedAt: t0}}
	if got := list(t, s); !slices.Equal(got, want) {
		t.Errorf("List() = %+v, want %+v", got, want)
	}
}

// 子の無い組、ファイル名に使えない ID、自分を起こした組、知らない経路は書かない。
func TestStore_Put_書かない組(t *testing.T) {
	for name, rec := range map[string]Record{
		"子が空":         {Parent: mother, Via: ViaSpawn},
		"子が ID の形でない": {Parent: mother, Child: "../x", Via: ViaSpawn},
		"親が ID の形でない": {Parent: "a/b", Child: childA, Via: ViaSpawn},
		"親と子が同じ":      {Parent: childA, Child: childA, Via: ViaSpawn},
		"知らない経路":      {Parent: mother, Child: childA, Via: "tell"},
	} {
		t.Run(name, func(t *testing.T) {
			s := memStore()
			if err := s.Put(rec, t0); err == nil {
				t.Errorf("Put(%+v) が通った", rec)
			}
			if got := list(t, s); len(got) != 0 {
				t.Errorf("List() = %+v, want 空", got)
			}
		})
	}
}

// 置き場が無ければ List は空で、Prune は何もしない。
func TestStore_置き場が無い(t *testing.T) {
	s := memStore()
	if got := list(t, s); len(got) != 0 {
		t.Errorf("List() = %+v, want 空", got)
	}
	if n, err := s.Prune(t0, func(string) bool { return false }); n != 0 || err != nil {
		t.Errorf("Prune() = %d, %v", n, err)
	}
}

// Prune は、Retention より古く、子が台帳にもう無い組だけを消す。子が台帳にある間は古くても残し、書いて間もない組は
// 子が台帳にまだ無くても残す (起こした直後は daemon の tick がまだ子を書いていない)。
func TestStore_Prune(t *testing.T) {
	s := memStore()
	old := t0.Add(-Retention - time.Minute)
	put(t, s, Record{Parent: mother, Child: childA, Via: ViaSpawn}, old)
	put(t, s, Record{Parent: mother, Child: childB, Via: ViaSpawn}, old)
	put(t, s, Record{Parent: mother, Child: grand, Via: ViaSpawn}, t0.Add(-time.Hour))
	age(t, s, old)
	put(t, s, Record{Parent: mother, Child: grand, Via: ViaSpawn}, t0.Add(-time.Hour))

	known := func(child string) bool { return child == childB }
	n, err := s.Prune(t0, known)
	if n != 1 || err != nil {
		t.Fatalf("Prune() = %d, %v, want 1 件", n, err)
	}
	var left []string
	for _, r := range list(t, s) {
		left = append(left, r.Child)
	}
	slices.Sort(left)
	if want := []string{childB, grand}; !slices.Equal(left, want) {
		t.Errorf("残った子 = %q, want %q", left, want)
	}
}

// age は置き場の全部のファイルの mtime を at にする。
func age(t *testing.T, s Store, at time.Time) {
	t.Helper()
	entries, err := afero.ReadDir(s.FS, s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := s.FS.Chtimes(filepath.Join(s.Dir, e.Name()), at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func descents(got []Descent) []string {
	out := make([]string, 0, len(got))
	for _, d := range got {
		out = append(out, d.Child+"@"+string(rune('0'+d.Depth)))
	}
	return out
}

// Descendants は root から起こされたセッションを、浅い順、同じ深さなら書いた順にたどる。root が起こしていない
// セッションと、親の無い組は載らない。
func TestDescendants(t *testing.T) {
	recs := []Record{
		{Parent: mother, Child: childB, Via: ViaSpawn, CreatedAt: t0.Add(2 * time.Minute)},
		{Parent: mother, Child: childA, Via: ViaSpawn, CreatedAt: t0.Add(time.Minute)},
		{Parent: childA, Child: grand, Via: ViaHand, Memo: "m1", CreatedAt: t0.Add(3 * time.Minute)},
		{Parent: other, Child: "0a000000-0000-4000-8000-0000000000ff", Via: ViaSpawn, CreatedAt: t0},
		{Child: other, Via: ViaSpawn, CreatedAt: t0},
	}
	got := Descendants(recs, mother)
	if want := []string{childA + "@1", childB + "@1", grand + "@2"}; !slices.Equal(descents(got), want) {
		t.Fatalf("Descendants() = %q, want %q", descents(got), want)
	}
	if got[2].Parent != childA || got[2].Via != ViaHand || got[2].Memo != "m1" {
		t.Errorf("孫の組 = %+v, want 親 %s、経路 hand、メモ m1", got[2].Record, childA)
	}
	if got := Descendants(recs, grand); len(got) != 0 {
		t.Errorf("誰も起こしていないセッションの先 = %q, want 空", descents(got))
	}
}

// 渡した先が渡した元へ渡し返していても (循環)、どのセッションも 1 回だけ、浅い方の深さで載り、root 自身は載らない。
func TestDescendants_循環(t *testing.T) {
	recs := []Record{
		{Parent: mother, Child: childA, Via: ViaSpawn, CreatedAt: t0},
		{Parent: childA, Child: childB, Via: ViaHand, CreatedAt: t0.Add(time.Minute)},
		{Parent: childB, Child: mother, Via: ViaHand, CreatedAt: t0.Add(2 * time.Minute)},
		{Parent: childB, Child: childA, Via: ViaHand, CreatedAt: t0.Add(3 * time.Minute)},
		{Parent: mother, Child: childB, Via: ViaHand, CreatedAt: t0.Add(4 * time.Minute)},
	}
	got := Descendants(recs, mother)
	if want := []string{childA + "@1", childB + "@1"}; !slices.Equal(descents(got), want) {
		t.Fatalf("Descendants() = %q, want %q", descents(got), want)
	}
	// models/lineage の ReturnShown: 渡した作業が root へ戻る形になったら、root へ渡し返した先に印が付く。
	if got[0].Returned || !got[1].Returned {
		t.Errorf("Returned = %v / %v, want false / true (root へ渡し返したのは childB だけ)", got[0].Returned, got[1].Returned)
	}
}

func TestDescendants_渡し返しが無ければ印を付けない(t *testing.T) {
	recs := []Record{
		{Parent: mother, Child: childA, Via: ViaSpawn, CreatedAt: t0},
		{Parent: childA, Child: childB, Via: ViaHand, CreatedAt: t0.Add(time.Minute)},
		{Parent: childB, Child: childA, Via: ViaHand, CreatedAt: t0.Add(2 * time.Minute)},
		{Child: mother, Via: ViaSpawn, CreatedAt: t0},
	}
	for _, d := range Descendants(recs, mother) {
		if d.Returned {
			t.Errorf("%s の Returned = true, want false (root へ渡した組が無い)", d.Child)
		}
	}
}
