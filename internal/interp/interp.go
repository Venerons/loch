// Package interp executes Loch programs. The nodes of the syntax tree are first
// translated into Go functions, each of which executes a statement or evaluates
// an expression by calling the functions of the nodes it contains: see executor
// and evaluator. A function is translated when it is called for the first time.
//
// Programs must first be verified by the package checker, which also records in
// the syntax tree the types needed here. The interpreter does not trust it
// blindly, though: what comes from dynamic code can only be verified when it is
// executed.
package interp

import (
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/jit"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Interpreter executes programs.
type Interpreter struct {
	// These can be set before executing a program.
	Arguments   []string       // of the program; none by default
	Input       *Input         // the standard input; empty by default
	ErrorOutput io.Writer      // the standard error; the same as output by default
	Location    *time.Location // the time zone of std/time; that of the computer by default
	Resources   fs.FS          // for os.read_resource; the directory of the program by default

	// JIT is "off" to never compile functions to machine code. By default, it is the
	// value of the environment variable LOCH_JIT. The others are useful to those who
	// work on the compiler: "all" compiles everything possible at once, "verify" also
	// verifies what the compiler says about the references, "trace" prints what happens
	// to each function and loop, and "dump" also prints the instructions.
	JIT string

	started     time.Time // when the interpreter was created
	output      io.Writer
	predeclared *namespace
	session     *namespace // the module of the interactive session, if there is one

	random *rand.Rand // used by std/random and std/arrays

	scheduler
	failed []*Task // the tasks ended with an exception that can be waited for

	// methods contains the methods of the declared types.
	methods map[*types.Type]map[string]*Function

	// standardModules contains the modules of the standard library that have no
	// source code, being closely tied to the interpreter. libraryFunctions
	// contains the functions that the others declare without a body.
	standardModules  map[string]*Module
	libraryFunctions map[string]map[string]nativeFunction
	fixedFunctions   map[string]map[string]fixedFunction // see fixedLibrary
	modules          map[*loader.Module]*Module          // the modules already executed

	codes map[*ast.FunctionLit]*code // see codeOf

	machine  *jit.Machine // nil until the first function is compiled
	verifier *verifier    // nil if it is not required: see JIT
}

// call is a call to a function written in Loch, or the import of a file.
type call struct {
	name string         // empty for imports
	pos  token.Position // of the call
}

// New creates an interpreter that writes the output of programs to output.
func New(output io.Writer) *Interpreter {
	in := &Interpreter{
		Input:       NewInput(strings.NewReader("")),
		ErrorOutput: output,
		Location:    time.Local,
		JIT:         os.Getenv("LOCH_JIT"),

		started:   time.Now(),
		output:    output,
		random:    newRandom(rand.Uint64()),
		scheduler: newScheduler(),
		methods:   make(map[*types.Type]map[string]*Function),
		modules:   make(map[*loader.Module]*Module),
		codes:     make(map[*ast.FunctionLit]*code),
	}
	in.fixedFunctions = in.fixedLibrary()
	in.predeclared = in.newPredeclared()
	in.standardModules = map[string]*Module{
		"std/errors": in.newErrorsModule(),
		"std/sync":   {}, // it only contains types, which the checker takes care of
	}
	in.libraryFunctions = in.library()
	return in
}

// Run executes a program that has been checked. The error it returns is an
// *Exception if it is an exception that the program has not caught, a *Deadlock,
// or a *token.Error if it is a mistake in the program found during the
// execution. There can be several, joined by errors.Join: see Close. If the
// program has called os.exit, the error is an *Exit, and it is the only one.
func (in *Interpreter) Run(main *loader.Module) error {
	err := in.runModule(main, newNamespace())
	if _, ok := err.(*Exit); ok {
		return err
	}
	return errors.Join(err, in.Close())
}

// Close ends the program. It returns the exceptions of the tasks that nobody has
// waited for, which would otherwise go unnoticed.
func (in *Interpreter) Close() error {
	return errors.Join(in.unobserved()...)
}

// RunEntry executes an entry of the interactive session. All the entries belong
// to the same module. The values of expressions are printed. The tasks that have
// not ended continue when one of the following entries waits for something. At
// the end of the session, call Close.
func (in *Interpreter) RunEntry(entry *loader.Module) error {
	if in.session == nil {
		// The functions of the previous entries must see also the variables that
		// hide a predeclared name later. For this reason, here these names are
		// like those of the module, which can be declared again.
		in.session = in.newPredeclared()
	}
	return in.runModule(entry, in.session)
}

func (in *Interpreter) runModule(module *loader.Module, variables *namespace) error {
	if in.Resources == nil {
		// In the interactive session, which has no file, it is the current directory.
		in.Resources = os.DirFS(filepath.Dir(module.Path))
	}
	in.current.calls, in.current.base = nil, 0
	return untilTermination(func() {
		thrown := in.attempt(func() { in.executeModule(module, variables) })
		if thrown != nil {
			in.describe(thrown)
			panic(termination{thrown})
		}
	})
}

// declareAll declares the methods and functions of a module, which are visible
// everywhere in it, also before their declaration.
func (in *Interpreter) declareAll(statements []ast.Stmt, f *frame) {
	for _, statement := range statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			in.declareFunction(n, f)
		case *ast.MethodDecl:
			receiver := n.Static.Name
			if n.Static.Instance != nil {
				receiver = n.Static.Instance.Generic.Name
			}
			var method *Function
			if name := receiver + "." + n.Name; n.Function.Body == nil {
				method = in.libraryMethod(name, n)
			} else {
				method = in.newFunction(name, n.Function, f)
				method.isMethod = true
			}
			if in.methods[n.Static] == nil {
				in.methods[n.Static] = make(map[string]*Function)
			}
			in.methods[n.Static][n.Name] = method
		}
	}
}
