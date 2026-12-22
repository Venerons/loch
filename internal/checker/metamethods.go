package checker

import (
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// signatures contains the metamethods that can be declared, with their
// signatures as they appear in SPEC.md. T is the type that declares them.
var signatures = map[string]string{
	"__add": "(other U) R", "__sub": "(other U) R", "__mul": "(other U) R", "__div": "(other U) R", "__mod": "(other U) R",
	"__neg": "() R", "__eq": "(other T) bool", "__compare": "(other T) int",
	"__index": "(key K) V", "__setindex": "(key K, value V)", "__call": "",
	"__length": "() int", "__iter": "() iter[...]", "__tostring": "() string",
}

// metamethodType returns the type of a metamethod declared for the given type,
// if it can only have one, and nil otherwise. The declaration can omit the types
// that it contains.
func metamethodType(name string, receiver *types.Type) *types.Type {
	switch name {
	case "__eq":
		return types.FunctionOf([]*types.Type{receiver}, types.BoolType)
	case "__compare":
		return types.FunctionOf([]*types.Type{receiver}, types.IntType)
	case "__length":
		return types.FunctionOf(nil, types.IntType)
	case "__tostring":
		return types.FunctionOf(nil, types.StringType)
	}
	return nil
}

// metamethodShape verifies that a metamethod exists and that its type t is
// valid. The receiver is nil for the methods of an interface: then, __eq and
// __compare can have a parameter of any type.
func (c *Checker) metamethodShape(pos token.Position, name string, receiver, t *types.Type) bool {
	signature, exists := signatures[name]
	if !exists {
		c.fail(pos, "there is no metamethod %s: the names that begin with __ are reserved", name)
		return false
	}
	valid := true
	switch name {
	case "__call":
	case "__eq", "__compare", "__length", "__tostring":
		if receiver == nil && len(t.Parameters) == 1 {
			receiver = t.Parameters[0]
		}
		valid = types.Identical(t, metamethodType(name, receiver))
	case "__iter":
		valid = len(t.Parameters) == 0 && len(t.Results) == 1 && t.Results[0].Kind == types.Iterator
	case "__setindex":
		valid = len(t.Parameters) == 2 && !t.Variadic && len(t.Results) == 0
	case "__neg":
		valid = len(t.Parameters) == 0 && len(t.Results) == 1
	default:
		valid = len(t.Parameters) == 1 && !t.Variadic && len(t.Results) == 1
	}
	if !valid {
		if receiver != nil {
			signature = strings.ReplaceAll(signature, "T", receiver.String())
		}
		c.fail(pos, "the metamethod %s must be declared as %s%s", name, name, signature)
	}
	return valid
}

// metamethod verifies that a metamethod of type t can be declared.
func (c *Checker) metamethod(n *ast.MethodDecl, receiver, t *types.Type) bool {
	if !c.metamethodShape(n.Pos(), n.Name, receiver, t) {
		return false
	}
	if operation := existingOperation(n.Name, receiver); operation != "" {
		c.fail(n.Pos(), "%s cannot be declared for %v: a metamethod cannot redefine %s", n.Name, receiver, operation)
		return false
	}
	other := map[string]string{"__eq": "__compare", "__compare": "__eq"}[n.Name]
	if receiver.Methods[other] != nil {
		c.fail(n.Pos(), "the type %v already has the metamethod %s, which defines == too", receiver, other)
		return false
	}
	if n.Name == "__length" {
		c.later(func() { // the method could be declared later
			if receiver.Field("length") != nil || receiver.Methods["length"] != nil {
				c.fail(n.Pos(), "the type %v already has a member length", receiver)
			}
		})
	}
	return true
}

// existingOperation describes the operation that a metamethod would redefine. It
// is empty if the values of the type do not have it.
func existingOperation(name string, t *types.Type) string {
	is := func(kinds ...types.Kind) bool {
		for _, kind := range kinds {
			if t.Kind == kind {
				return true
			}
		}
		return false
	}
	for _, operator := range []token.Kind{token.Plus, token.Minus, token.Star, token.Slash, token.Percent} {
		if name == types.OperatorMetamethod(operator) && arithmetic(operator, t, t) != nil {
			return "the operator " + operator.String()
		}
	}
	switch name {
	case "__neg":
		if t.IsNumeric() {
			return "the operator -"
		}
	case "__eq", "__compare":
		// Structs, arrays and maps are compared by identity, which can be
		// changed. Functions are not compared at all.
		if !is(types.Struct, types.Array, types.Map, types.Function) {
			return "the operator =="
		}
	case "__index", "__setindex":
		if is(types.String, types.Array, types.Map) {
			return "the access to the elements"
		}
	case "__call":
		if is(types.Function) {
			return "the call"
		}
	case "__length":
		if is(types.String, types.Array, types.Map) {
			return "the member length"
		}
	case "__iter":
		if is(types.String, types.Array, types.Map, types.Channel, types.Iterator) {
			return "the iteration"
		}
	}
	return ""
}
