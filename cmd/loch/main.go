// Command loch is the interpreter for the Loch programming language.
//
// The language is described in SPEC.md at the root of the repository.
package main

import (
	"fmt"
	"os"
	"runtime/debug"
)

const usage = `Loch is an interpreted scripting language.

Usage:

	loch                                 start an interactive session
	loch run [--strict] FILE [ARGS...]   check and run a program
	loch check [--strict] FILE           check a program without running it
	loch fmt FILE...                     format source files
	loch version                         show the version of Loch
	loch help                            show this help
`

func main() {
	if len(os.Args) < 2 {
		fail("the interactive session is not implemented yet")
	}

	switch command := os.Args[1]; command {
	case "run", "check", "fmt":
		fail(command + ": not implemented yet")
	case "version", "--version":
		fmt.Println("loch " + version())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "loch: unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}
}

// version returns the version of this executable.
//
// The version is not written in the source code: "go build" derives it from the
// git tags of the repository and records it in the executable. On a commit
// without a tag it is a pseudo-version, which includes the time and the hash of
// the commit. It is "(devel)" if the information is missing, for example when
// building outside a git repository.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// fail prints an error message to standard error and exits with status 2.
func fail(message string) {
	fmt.Fprintln(os.Stderr, "loch: "+message)
	os.Exit(2)
}
