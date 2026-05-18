package main

import (
	"fmt"
	"os"

	"github.com/Venerons/kira-lang/repl"
)

const VERSION = "0.1.0"

func main() {
	fmt.Printf("Welcome to kira-lang v%s.\n", VERSION)
	repl.Start(os.Stdin, os.Stdout)
}
