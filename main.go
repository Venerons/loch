package main

import (
	"fmt"
	"os"

	"github.com/Venerons/kira-lang/repl"
)

const VERSION = "0.1.0"

// $0 version
// $0 repl
// echo "let x = 5; x;" | $0 repl
// echo "let x = 5; x;" | $0
// $0 repl < test.kira
// $0 repl < test.kira > output.txt
// $0 -f test.kira
// $0 -f test.kira > output.txt
// $0 test.kira

func main() {
	fmt.Printf("Welcome to kira-lang v%s.\n", VERSION)
	repl.Start(os.Stdin, os.Stdout)
}
