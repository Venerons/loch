package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/token"
)

const (
	prompt             = "> "
	continuationPrompt = "... " // when an entry goes on in the next line
)

// interact runs an interactive session: it reads entries from input, executes
// each of them as soon as it is complete, and writes the results to output. It
// ends when the input does.
//
// This is often called a REPL: read, evaluate, print, loop.
func interact(input io.Reader, output io.Writer) {
	interpreter := interp.New(output)
	modules := loader.New()
	reader := bufio.NewReader(input)
	entry := ""
	for {
		if entry == "" {
			fmt.Fprint(output, prompt)
		} else {
			fmt.Fprint(output, continuationPrompt)
		}
		line, readError := reader.ReadString('\n')
		atEnd := readError != nil
		entry += line

		tree, err := parser.ParseEntry("input", entry)
		var syntaxError *token.Error
		if errors.As(err, &syntaxError) && syntaxError.Incomplete && !atEnd {
			continue
		}
		entry = ""
		if err == nil {
			err = execute(interpreter, modules, tree)
		}
		if atEnd {
			fmt.Fprintln(output) // leave the line of the prompt
		}
		if err != nil {
			reportEntryError(output, err)
		}
		if atEnd {
			return
		}
	}
}

// execute loads the modules imported by an entry and executes it. The paths of
// the modules are relative to the current directory.
func execute(interpreter *interp.Interpreter, modules *loader.Loader, tree *ast.File) error {
	entry, err := modules.LoadImports(tree, ".")
	if err != nil {
		return err
	}
	return interpreter.RunEntry(entry)
}

// reportEntryError describes an error without its position, which is not useful
// when the entry is just above.
func reportEntryError(output io.Writer, err error) {
	var thrown *interp.Exception
	var mistake *token.Error
	switch {
	case errors.As(err, &thrown):
		fmt.Fprintf(output, "%s\n%s", thrown.Description(), thrown.StackTrace())
	case errors.As(err, &mistake):
		fmt.Fprintf(output, "check error: %s\n", mistake.Message)
	default:
		fmt.Fprintln(output, err)
	}
}
