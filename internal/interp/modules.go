package interp

import (
	"path"
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

func (in *Interpreter) importModule(spec *ast.Import, s *scope) {
	if strings.HasPrefix(spec.Path, "./") || strings.HasPrefix(spec.Path, "../") {
		fail(spec.Pos(), "not implemented yet: importing files")
	}
	module, ok := in.standardModules[spec.Path]
	if !ok {
		fail(spec.Pos(), "there is no module %q", spec.Path)
	}

	declare := func(name string, value Value) {
		in.checkNew(spec.Pos(), name, s)
		s.declare(name, variable{value: value, constant: true})
	}
	switch spec.Name {
	case ".":
		for name, value := range module.exports {
			declare(name, value)
		}
	case "":
		declare(path.Base(spec.Path), moduleValue(module))
	default:
		declare(spec.Name, moduleValue(module))
	}
}

func (in *Interpreter) newErrorsModule() *Module {
	module := &Module{path: "std/errors", exports: make(map[string]Value)}

	types := []*Type{
		genericError, typeError, nilError, indexError, divisionError, conversionError,
		channelError, stackOverflowError, timeoutError, assertionError,
	}
	for _, t := range types {
		module.exports[t.name] = typeValue(t)
	}

	function := func(name string, parameters int, native func(token.Position, []Value) []Value) {
		module.exports[name] = functionValue(&Function{name: name, parameters: parameters, native: native})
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
