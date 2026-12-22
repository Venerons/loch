package interp

import (
	"maps"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

// executeModule executes a module in the given scope, starting from the modules
// it imports.
func (in *Interpreter) executeModule(module *loader.Module, s *scope) {
	for _, spec := range module.File.Imports {
		in.importModule(spec, module.Imports[spec.Path], s)
	}
	in.declareAll(module.File.Statements, s)
	in.executeStatements(module.File.Statements, module.File.HasDefer, s)
}

// importModule declares what is imported by a module in its scope. The source is
// nil for the modules of the standard library.
func (in *Interpreter) importModule(spec *ast.Import, source *loader.Module, s *scope) {
	var module *Module
	if spec.IsStandard() {
		module = in.standardModules[spec.Path]
		if module == nil {
			fail(spec.Pos(), "there is no module %q", spec.Path)
		}
	} else {
		module = in.importFile(spec, source)
	}

	if spec.Name != "." {
		in.checkNew(spec.Pos(), spec.Name, s)
		s.declare(spec.Name, variable{value: moduleValue(module), constant: true})
		return
	}
	// The order is not important, except to always report the same error.
	for _, name := range slices.Sorted(maps.Keys(module.exports)) {
		in.checkNew(spec.Pos(), name, s)
		s.share(name, module.exports[name])
	}
}

// importFile returns the module defined by a file, executing it if this is the
// first time that it is imported.
func (in *Interpreter) importFile(spec *ast.Import, source *loader.Module) *Module {
	if module, ok := in.modules[source]; ok {
		return module
	}

	// In stack traces, the import is what has started the execution.
	in.calls = append(in.calls, call{pos: spec.Pos()})
	s := newScope(in.universe)
	in.executeModule(source, s)
	in.calls = in.calls[:len(in.calls)-1]

	module := &Module{path: spec.Path, exports: make(map[string]*variable)}
	for _, name := range exportedNames(source.File) {
		if v := s.variables[name]; v != nil { // nil for the blank identifier
			module.exports[name] = v
		}
	}
	in.modules[source] = module
	return module
}

func exportedNames(file *ast.File) []string {
	var names []string
	addVariables := func(decl *ast.VarDecl) {
		for _, name := range decl.Names {
			if decl.Exported {
				names = append(names, name.Name)
			}
		}
	}
	for _, statement := range file.Statements {
		switch n := statement.(type) {
		case *ast.VarDecl:
			addVariables(n)
		case *ast.VarGroup:
			for _, decl := range n.Decls {
				addVariables(decl)
			}
		case *ast.TypeDecl:
			if n.Exported {
				names = append(names, n.Name)
			}
		case *ast.FunctionDecl:
			if n.Exported {
				names = append(names, n.Name)
			}
		}
	}
	return names
}

func (in *Interpreter) newErrorsModule() *Module {
	module := &Module{path: "std/errors", exports: make(map[string]*variable)}
	export := func(name string, value Value) {
		module.exports[name] = &variable{value: value, constant: true}
	}

	types := []*Type{
		genericError, typeError, nilError, indexError, divisionError, conversionError,
		channelError, stackOverflowError, timeoutError, assertionError,
	}
	for _, t := range types {
		export(t.name, typeValue(t))
	}

	function := func(name string, parameters int, native func(token.Position, []Value) []Value) {
		export(name, functionValue(&Function{name: name, parameters: parameters, native: native}))
	}
	function("new", 1, func(pos token.Position, arguments []Value) []Value {
		message := checkString(pos, arguments[0], "the message of an error")
		return []Value{newError(genericError, message, nilValue)}
	})
	function("wrap", 2, func(pos token.Position, arguments []Value) []Value {
		checkError(pos, arguments[0])
		message := checkString(pos, arguments[1], "the message of an error")
		message += ": " + in.errorMessage(pos, arguments[0])
		return []Value{newError(genericError, message, arguments[0])}
	})
	function("cause", 1, func(pos token.Position, arguments []Value) []Value {
		checkError(pos, arguments[0])
		if arguments[0].kind() != KindError {
			return []Value{nilValue}
		}
		return []Value{arguments[0].asError().cause}
	})
	function("stack", 1, func(pos token.Position, arguments []Value) []Value {
		checkError(pos, arguments[0])
		trace := ""
		if exception := exceptionOf(arguments[0]); exception != nil && *exception != nil {
			trace = (*exception).StackTrace()
		}
		return []Value{stringValue(trace)}
	})
	return module
}

func checkString(pos token.Position, v Value, what string) string {
	if v.kind() != KindString {
		throw(pos, typeError, "%s must be a string, not %s", what, v.typeName())
	}
	return v.asString()
}

func checkError(pos token.Position, v Value) {
	if !hasType(v, errorInterface) {
		throw(pos, typeError, "expected an error, not %s", v.typeName())
	}
}
