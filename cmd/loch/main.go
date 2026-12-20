// Command loch is the interpreter for the Loch programming language.
//
// The language is described in SPEC.md at the root of the repository.
package main

import (
	"fmt"
	"os"
)

const usage = `Loch is an interpreted scripting language.

Usage:

	loch                                 start an interactive session
	loch run [--strict] FILE [ARGS...]   check and run a program
	loch check [--strict] FILE           check a program without running it
	loch fmt FILE...                     format source files
	loch help                            show this help
`

func main() {
	if len(os.Args) < 2 {
		fail("the interactive session is not implemented yet")
	}

	switch command := os.Args[1]; command {
	case "run", "check", "fmt":
		fail(command + ": not implemented yet")
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "loch: unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}
}

// fail prints an error message to standard error and exits with status 2.
func fail(message string) {
	fmt.Fprintln(os.Stderr, "loch: "+message)
	os.Exit(2)
}
