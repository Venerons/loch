package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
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
	module := in.standardModules[spec.Path]
	if !spec.IsStandard() {
		module = in.importFile(spec, source)
	}
	if spec.Name != "." {
		s.share(spec.Name, &variable{module: module})
		return
	}
	for name, v := range module.exports {
		s.share(name, v)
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
	s := in.newModuleScope()
	in.executeModule(source, s)
	in.current.calls = in.current.calls[:len(in.current.calls)-1]

	module := &Module{exports: make(map[string]*variable)}
	for _, name := range source.File.ExportedNames() {
		if v := s.variables[name]; v != nil { // nil for types and for the blank identifier
			module.exports[name] = v
		}
	}
	in.modules[source] = module
	return module
}

func (in *Interpreter) newModuleScope() *scope {
	s := newScope(in.universe)
	s.isModule = true
	return s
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

func (in *Interpreter) newTimeModule() *Module {
	sleep := &Function{name: "sleep", typ: types.TimeFunctions["sleep"]}
	sleep.native = func(pos token.Position, arguments []Value) []Value {
		in.wakeAfter(arguments[0].asFloat())
		in.suspend(pos)
		return nil
	}
	module := &Module{exports: map[string]*variable{"sleep": {value: functionValue(sleep), typ: sleep.typ}}}
	for name, seconds := range types.TimeUnits {
		module.exports[name] = &variable{value: floatValue(seconds), typ: types.FloatType}
	}
	return module
}
