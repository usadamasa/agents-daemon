package main

// cobra の木の全体に対して、--json の宣言の検査と名前の一意性が外れていないことを確かめる。

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// commandTree は root から辿れる全コマンド (help と completion を除く) を返す。
func commandTree(root *cobra.Command) []*cobra.Command {
	var all []*cobra.Command
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		all = append(all, c)
		for _, sub := range c.Commands() {
			if sub.Name() != "help" && sub.Name() != "completion" {
				walk(sub)
			}
		}
	}
	walk(root)
	return all
}

var errRanBody = errors.New("本体まで進んだ")

// どのコマンドも、--json を付けて打つと、Unsupported の宣言 (自分か親) があれば本体 (RunE、PreRunE) に入る前に
// --json の error で止まり、宣言が無ければ本体まで進む。root 以外が PersistentPreRun を持つと root の検査が
// 呼ばれなくなるので、この性質で拾う。
func TestRootCmd_json非対応の宣言はどのコマンドでも本体の前に効く(t *testing.T) {
	for _, path := range leafPaths(t) {
		root := newRootCmd()
		args := strings.Fields(path)[1:]
		leaf, _, err := root.Find(args)
		if err != nil {
			t.Fatalf("Find(%v): %v", args, err)
		}
		// 本体を差し替え、引数と flag の検査を外して、PersistentPreRunE の後に何が呼ばれるかだけを見る。
		ranPre := false
		leaf.Args = cobra.ArbitraryArgs
		leaf.PreRun = nil
		leaf.PreRunE = func(*cobra.Command, []string) error { ranPre = true; return nil }
		leaf.Run = nil
		leaf.RunE = func(*cobra.Command, []string) error { return errRanBody }
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		root.SetArgs(append([]string{"--json"}, args...))
		err = root.Execute()

		if rejectsJSON(leaf) {
			if ranPre || errors.Is(err, errRanBody) || err == nil || !strings.Contains(err.Error(), "--json") {
				t.Errorf("%s は非対応を宣言しているが、--json で本体へ進んだか別の error になった (PreRunE=%v, err=%v)", path, ranPre, err)
			}
			continue
		}
		if !ranPre || !errors.Is(err, errRanBody) {
			t.Errorf("%s は --json に対応するが、本体まで進まない (PreRunE=%v, err=%v)", path, ranPre, err)
		}
	}
}

// leafPaths は子を持たないコマンドの CommandPath を返す。
func leafPaths(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, c := range commandTree(newRootCmd()) {
		if !c.HasSubCommands() {
			paths = append(paths, c.CommandPath())
		}
	}
	if len(paths) == 0 {
		t.Fatal("葉のコマンドが無い")
	}
	return paths
}

// root 以外のコマンドは PersistentPreRun を持たず (持つと root の --json の検査が呼ばれない)、同じ親の下の
// コマンドの名前と別名は family をまたいで重ならない (重なると Find が先に足した方だけを引く)。
func TestRootCmd_持続フックはrootだけでコマンド名は兄弟で一意(t *testing.T) {
	root := newRootCmd()
	for _, c := range commandTree(root) {
		if c != root && (c.PersistentPreRun != nil || c.PersistentPreRunE != nil) {
			t.Errorf("%s が PersistentPreRun を持つ", c.CommandPath())
		}
		seen := map[string]string{}
		for _, sub := range c.Commands() {
			for _, name := range append([]string{sub.Name()}, sub.Aliases...) {
				if prev, dup := seen[name]; dup {
					t.Errorf("%s の下で %q が %s と %s に重なる", c.CommandPath(), name, prev, sub.CommandPath())
				}
				seen[name] = sub.CommandPath()
			}
		}
	}
}
