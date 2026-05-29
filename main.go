package main

import (
	"fmt"
	"os"

	"github.com/venerons/loch/repl"
)

const VERSION = "0.1.0"

// $0 version
// $0 repl
// echo "let x = 5; x;" | $0 repl
// echo "let x = 5; x;" | $0
// $0 repl < test.loch
// $0 repl < test.loch > output.txt
// $0 -f test.loch
// $0 -f test.loch > output.txt
// $0 test.loch

func main() {
	fmt.Printf("Welcome to loch v%s.\n", VERSION)
	repl.Start(os.Stdin, os.Stdout)
}
