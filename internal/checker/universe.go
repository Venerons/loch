package checker

import "github.com/venerons/loch/internal/types"

// newUniverse creates the scope of the predeclared names, which encloses the
// scopes of all modules.
func newUniverse() *scope {
	symbols := map[string]*symbol{
		"nil":   {kind: constantSymbol, typ: types.NilType},
		"true":  {kind: constantSymbol, typ: types.BoolType},
		"false": {kind: constantSymbol, typ: types.BoolType},

		"object": {kind: typeSymbol, typ: types.ObjectType},
		// Without type arguments, it is a task that has no result.
		"task": {kind: typeSymbol, typ: types.TaskOf()},
		// These always need type arguments: see typeOf.
		"channel": {kind: typeSymbol},
		"iter":    {kind: typeSymbol},
	}
	for _, t := range []*types.Type{
		types.AnyType, types.BoolType, types.IntType, types.FloatType, types.ByteType,
		types.StringType, types.ErrorType,
		types.Comparable, types.Hashable, types.Ordered, types.Number,
	} {
		symbols[t.Name] = &symbol{kind: typeSymbol, typ: t}
	}

	for name, t := range types.Functions {
		sym := &symbol{kind: constantSymbol, typ: t}
		if name == "clone" || name == "min" || name == "max" || name == "next" {
			sym.builtin = name
		}
		symbols[name] = sym
	}
	return &scope{symbols: symbols}
}

// standardModules contains the modules of the standard library.
var standardModules = map[string]*module{
	"std/errors": newErrorsModule(),
	"std/sync": {exports: map[string]*symbol{
		"Mutex":     {kind: typeSymbol, typ: types.MutexType},
		"LockError": {kind: typeSymbol, typ: types.LockError},
	}},
	"std/time": newTimeModule(),
}

func newErrorsModule() *module {
	exports := make(map[string]*symbol)
	for _, t := range types.ErrorTypes {
		exports[t.Name] = &symbol{kind: typeSymbol, typ: t}
	}
	for name, t := range types.ErrorFunctions {
		exports[name] = &symbol{kind: constantSymbol, typ: t}
	}
	return &module{exports: exports}
}

func newTimeModule() *module {
	exports := make(map[string]*symbol)
	for name, t := range types.TimeFunctions {
		exports[name] = &symbol{kind: constantSymbol, typ: t}
	}
	for name := range types.TimeUnits {
		exports[name] = &symbol{kind: constantSymbol, typ: types.FloatType}
	}
	return &module{exports: exports}
}
