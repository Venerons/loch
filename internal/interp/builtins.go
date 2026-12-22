package interp

import (
	"io"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/token"
)

// newUniverse creates the scope of the predeclared names, which encloses the
// scopes of all modules.
func (in *Interpreter) newUniverse() *scope {
	universe := newScope(nil)
	constant := func(name string, value Value) {
		universe.declare(name, variable{value: value, constant: true})
	}
	constant("nil", nilValue)
	constant("true", boolValue(true))
	constant("false", boolValue(false))

	// printer creates a function that prints its arguments followed by end.
	printer := func(name, end string) {
		constant(name, functionValue(&Function{
			name:       name,
			parameters: 1,
			variadic:   true,
			native: func(_ token.Position, arguments []Value) []Value {
				io.WriteString(in.output, joinValues(arguments)+end)
				return nil
			},
		}))
	}
	printer("print", "")
	printer("println", "\n")

	function := func(name string, parameters int, variadic bool, native func(token.Position, []Value) []Value) {
		constant(name, functionValue(&Function{
			name: name, parameters: parameters, variadic: variadic, native: native,
		}))
	}
	function("tostring", 1, false, func(_ token.Position, arguments []Value) []Value {
		return []Value{stringValue(toString(arguments[0]))}
	})
	function("typeof", 1, false, func(_ token.Position, arguments []Value) []Value {
		return []Value{stringValue(typeOf(arguments[0]))}
	})
	function("assert", 2, true, func(pos token.Position, arguments []Value) []Value {
		if arguments[0].kind != KindBool {
			throw(pos, typeError, "a condition must be a bool, not %s", arguments[0].typeName())
		}
		if !arguments[0].asBool() {
			message := "assertion failed"
			if len(arguments) > 1 {
				message = joinValues(arguments[1:])
			}
			throw(pos, assertionError, "%s", message)
		}
		return nil
	})
	function("clone", 1, false, func(_ token.Position, arguments []Value) []Value {
		return []Value{clone(arguments[0])}
	})
	function("min", 2, true, func(pos token.Position, arguments []Value) []Value {
		return []Value{best(pos, token.Less, arguments)}
	})
	function("max", 2, true, func(pos token.Position, arguments []Value) []Value {
		return []Value{best(pos, token.Greater, arguments)}
	})

	constant("error", typeValue(errorInterface))
	return universe
}

// joinValues converts values to text, separated by spaces.
func joinValues(values []Value) string {
	words := make([]string, len(values))
	for i, value := range values {
		words[i] = toString(value)
	}
	return strings.Join(words, " ")
}

// typeOf returns the name of the type of a value, in the syntax of Loch.
//
// For now arrays and maps do not remember the types of their elements, so they
// all have the most general type.
func typeOf(v Value) string {
	switch v.kind {
	case KindArray:
		return "[]any"
	case KindMap:
		return "object"
	case KindFunction:
		return "fn"
	}
	return v.typeName()
}

// clone returns a shallow copy of arrays and maps, and the other values as they
// are.
func clone(v Value) Value {
	switch v.kind {
	case KindArray:
		return arrayValue(slices.Clone(v.asArray().elements))
	case KindMap:
		duplicate := newMap()
		for entry := v.asMap().first(); entry != nil; entry = v.asMap().after(entry) {
			duplicate.set(entry.key, entry.value)
		}
		return mapValue(duplicate)
	}
	return v
}

// best returns the value that comes before all the others in the order defined
// by the operator: the smallest for <, the largest for >.
func best(pos token.Position, operator token.Kind, values []Value) Value {
	result := values[0]
	// Comparing the first value with itself verifies that it can be ordered.
	ordered(pos, operator, result, result)
	for _, value := range values[1:] {
		if ordered(pos, operator, value, result) {
			result = value
		}
	}
	return result
}
