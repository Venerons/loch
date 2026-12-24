package interp

import (
	"fmt"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/resolver"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// executeModule executes a module, starting from the modules it imports, and
// puts its variables in the given namespace.
func (in *Interpreter) executeModule(module *loader.Module, variables *namespace) {
	file := module.File
	own := file.OwnNames()
	for _, spec := range file.Imports {
		in.importModule(spec, module.Imports[spec.Path], own, variables)
	}
	resolver.Resolve(file, variables.names, in.predeclared.names)
	variables.grow()

	f := newFrame(file.Frame, &Function{module: variables})
	in.declareAll(file.Statements, f)
	if file.HasDefer {
		in.withDeferred(f, func(f *frame) outcome { in.executeTopLevel(file, variables, f); return outcome{} })
	} else {
		in.executeTopLevel(file, variables, f)
	}
}

// executeTopLevel executes the statements of a module. In the interactive
// session, the values of the expressions used as statements are printed.
func (in *Interpreter) executeTopLevel(file *ast.File, variables *namespace, f *frame) {
	for _, statement := range file.Statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl: // already declared by declareAll
		case *ast.ExprStmt:
			values := in.translateAll(n.Expr)(f)
			if variables != in.session {
				continue
			}
			for _, value := range values {
				fmt.Fprintln(in.output, in.toLiteral(n.Pos(), value))
			}
		default:
			in.translateStatement(statement)(f)
		}
	}
}

// importModule declares what is imported by a module. The source is
// nil for the modules of the standard library that are not written in Loch. With
// "import .", the names that the module gives to something else are not imported.
func (in *Interpreter) importModule(spec *ast.Import, source *loader.Module, own []string, variables *namespace) {
	module := in.standardModules[spec.Path]
	if source != nil {
		module = in.importFile(spec, source)
	}
	if spec.Name != "." {
		variables.set(spec.Name, &variable{module: module})
		return
	}
	for name, v := range module.exports {
		if !slices.Contains(own, name) {
			variables.set(name, v)
		}
	}
}

// importFile returns the module defined by a file, executing it if this is the
// first time that it is imported.
func (in *Interpreter) importFile(spec *ast.Import, source *loader.Module) *Module {
	if module, ok := in.modules[source]; ok {
		return module
	}

	// In stack traces, the import is what has started the execution.
	in.current.calls = append(in.current.calls, call{pos: spec.Pos()})
	variables := newNamespace()
	in.executeModule(source, variables)
	in.current.calls = in.current.calls[:len(in.current.calls)-1]

	module := &Module{exports: make(map[string]*variable)}
	for _, name := range source.File.ExportedNames() {
		if v := variables.get(name); v != nil { // nil for types and for the blank identifier
			module.exports[name] = v
		}
	}
	in.modules[source] = module
	return module
}

func (in *Interpreter) newErrorsModule() *Module {
	module := &Module{exports: make(map[string]*variable)}
	function := func(name string, native nativeFunction) {
		f := &Function{name: name, typ: types.ErrorFunctions[name], native: native}
		module.exports[name] = &variable{value: functionValue(f), typ: f.typ}
	}
	function("new", func(_ token.Position, arguments []Value) []Value {
		return []Value{newError(types.GenericError, arguments[0].asString(), nilValue)}
	})
	function("wrap", func(pos token.Position, arguments []Value) []Value {
		message := arguments[1].asString() + ": " + in.errorMessage(pos, arguments[0])
		return []Value{newError(types.GenericError, message, arguments[0])}
	})
	function("cause", func(_ token.Position, arguments []Value) []Value {
		if arguments[0].kind() != types.Error {
			return []Value{nilValue}
		}
		return []Value{arguments[0].asError().cause}
	})
	function("stack", func(_ token.Position, arguments []Value) []Value {
		trace := ""
		if exception := exceptionOf(arguments[0]); exception != nil && *exception != nil {
			trace = (*exception).StackTrace()
		}
		return []Value{stringValue(trace)}
	})
	return module
}
