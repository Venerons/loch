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
	}
	for _, t := range []*types.Type{
		types.AnyType, types.BoolType, types.IntType, types.FloatType, types.ByteType,
		types.StringType, types.ErrorType,
	} {
		symbols[t.Name] = &symbol{kind: typeSymbol, typ: t}
	}

	values := types.VariadicOf([]*types.Type{types.AnyType})
	toString := types.FunctionOf([]*types.Type{types.AnyType}, types.StringType)
	symbols["print"] = &symbol{kind: constantSymbol, typ: values}
	symbols["println"] = &symbol{kind: constantSymbol, typ: values}
	symbols["tostring"] = &symbol{kind: constantSymbol, typ: toString}
	symbols["typeof"] = &symbol{kind: constantSymbol, typ: toString}
	symbols["assert"] = &symbol{
		kind: constantSymbol,
		typ:  types.VariadicOf([]*types.Type{types.BoolType, types.AnyType}),
	}

	// These types are used when the functions are not called directly.
	symbols["clone"] = &symbol{
		kind:    constantSymbol,
		typ:     types.FunctionOf([]*types.Type{types.AnyType}, types.AnyType),
		builtin: "clone",
	}
	for _, name := range []string{"min", "max"} {
		symbols[name] = &symbol{
			kind:    constantSymbol,
			typ:     types.VariadicOf([]*types.Type{types.AnyType, types.AnyType}, types.AnyType),
			builtin: name,
		}
	}
	return &scope{symbols: symbols}
}

// standardModules contains the modules of the standard library.
var standardModules = map[string]*module{"std/errors": newErrorsModule()}

func newErrorsModule() *module {
	exports := make(map[string]*symbol)
	for _, name := range []string{
		"Error", "TypeError", "NilError", "IndexError", "DivisionError", "ConversionError",
		"ChannelError", "StackOverflowError", "TimeoutError", "AssertionError",
	} {
		exports[name] = &symbol{kind: typeSymbol, typ: &types.Type{
			Kind:    types.Error,
			Name:    name,
			Methods: map[string]*types.Type{"message": types.FunctionOf(nil, types.StringType)},
		}}
	}

	function := func(name string, result *types.Type, parameters ...*types.Type) {
		exports[name] = &symbol{kind: constantSymbol, typ: types.FunctionOf(parameters, result)}
	}
	function("new", types.ErrorType, types.StringType)
	function("wrap", types.ErrorType, types.ErrorType, types.StringType)
	function("cause", types.OptionalOf(types.ErrorType), types.ErrorType)
	function("stack", types.StringType, types.ErrorType)
	return &module{exports: exports}
}
