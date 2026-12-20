// conformance は、models/ の TLA+ の性質が実装で担保されているかの対応表を点検する保守用の道具。repo の root で打つ。
//
//	conformance        点検して、担保の内訳を出す。問題があれば exit 1
//	conformance todo   models/conformance_todo.md を作り直す
//	conformance cases  Go でない実装のテストが読む、モデルの入力と答えの表を作り直す
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/usadamasa/agents-daemon/internal/modeltest"
	"github.com/usadamasa/agents-daemon/tools/conformance/conformance"
)

// caseTables は cases が書く表。今のモデルと同じことは、同じ module を回す Go のテストが確かめる。
var caseTables = []struct{ dir, module, file string }{
	{"models/noterepo", "NoteRepoGen", "gui/frontend/test/fixtures/NoteRepoGen.json"},
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "conformance: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 0:
		return check()
	case len(args) == 1 && args[0] == "todo":
		return writeTodo()
	case len(args) == 1 && args[0] == "cases":
		return writeCases()
	}
	return fmt.Errorf("知らない引数 %v (使えるのは todo と cases)", args)
}

func writeTodo() error {
	todo, err := conformance.RegenerateTodo(os.DirFS("."))
	if err != nil {
		return err
	}
	return os.WriteFile(conformance.TodoFile, []byte(todo), 0o600)
}

func writeCases() error {
	var errs []error
	for _, table := range caseTables {
		cases, err := modeltest.GenerateCases(table.dir, table.module)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		data, err := modeltest.EncodeCases(cases)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, os.WriteFile(table.file, data, 0o600))
	}
	return errors.Join(errs...)
}

func check() error {
	report, err := conformance.Check(os.DirFS("."))
	if err != nil {
		return err
	}
	fmt.Printf("generated %d、test %d、todo %d\n", report.Counts["generated"], report.Counts["test"], report.Counts["todo"])
	for _, p := range report.Problems {
		fmt.Println("NG: " + p)
	}
	if n := len(report.Problems); n > 0 {
		return fmt.Errorf("問題が %d 件ある", n)
	}
	return nil
}
