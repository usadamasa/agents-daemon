// conformance は、models/ の TLA+ の性質が実装で担保されているかの対応表を点検する保守用の道具。repo の root で打つ。
//
//	conformance        点検して、担保の内訳を出す。問題があれば exit 1
//	conformance todo   models/conformance_todo.md を作り直す
package main

import (
	"fmt"
	"os"

	"github.com/usadamasa/agents-daemon/tools/conformance/conformance"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "conformance: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	root := os.DirFS(".")
	if len(args) == 1 && args[0] == "todo" {
		todo, err := conformance.RegenerateTodo(root)
		if err != nil {
			return err
		}
		return os.WriteFile(conformance.TodoFile, []byte(todo), 0o600)
	}
	if len(args) > 0 {
		return fmt.Errorf("知らない引数 %v (使えるのは todo)", args)
	}
	report, err := conformance.Check(root)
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
