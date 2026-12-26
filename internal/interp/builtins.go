package interp

import (
	"io"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// newPredeclared creates the predeclared names, which are visible in all
// modules. Types are not included: the checker has already found out what their
// names stand for.
func (in *Interpreter) newPredeclared() *namespace {
	names := newNamespace()
	names.set("nil", &variable{value: nilValue, typ: types.AnyType, predeclared: true})
	names.set("true", &variable{value: boolValue(true), typ: types.BoolType, predeclared: true})
	names.set("false", &variable{value: boolValue(false), typ: types.BoolType, predeclared: true})

	function := func(name string, native nativeFunction) {
		f := &Function{name: name, typ: types.Functions[name], native: native}
		names.set(name, &variable{value: functionValue(f), typ: f.typ, predeclared: true})
	}
	function("print", func(pos token.Position, arguments []Value) []Value {
		io.WriteString(in.output, in.joinValues(pos, arguments))
		return nil
	})
	function("println", func(pos token.Position, arguments []Value) []Value {
		io.WriteString(in.output, in.joinValues(pos, arguments)+"\n")
		return nil
	})
	for _, name := range []string{"tostring", "typeof", "clone"} {
		function(name, in.fixedFunctions[""][name].native(types.Functions[name]))
	}
	function("assert", func(pos token.Position, arguments []Value) []Value {
		if !arguments[0].asBool() {
			message := "assertion failed"
			if len(arguments) > 1 {
				message = in.joinValues(pos, arguments[1:])
			}
			throw(pos, types.AssertionError, "%s", message)
		}
		return nil
	})
	function("next", func(pos token.Position, arguments []Value) []Value {
		return in.nextValues(pos, arguments[0])
	})
	function("min", func(pos token.Position, arguments []Value) []Value {
		return []Value{in.best(pos, token.Less, arguments)}
	})
	function("max", func(pos token.Position, arguments []Value) []Value {
		return []Value{in.best(pos, token.Greater, arguments)}
	})
	return names
}

// fixedPredeclared returns the predeclared functions that are fixed. Those called
// min and max are only used if there are two arguments, which is by far the most
// common case.
func (in *Interpreter) fixedPredeclared() map[string]fixedFunction {
	return map[string]fixedFunction{
		"tostring": func(pos token.Position, value, _, _ Value) Value { return stringValue(in.toString(pos, value)) },
		"typeof":   func(_ token.Position, value, _, _ Value) Value { return stringValue(value.typeName()) },
		"clone":    func(_ token.Position, value, _, _ Value) Value { return clone(value) },
		"min":      func(pos token.Position, x, y, _ Value) Value { return in.bestOfTwo(pos, token.Less, x, y) },
		"max":      func(pos token.Position, x, y, _ Value) Value { return in.bestOfTwo(pos, token.Greater, x, y) },
	}
}

// joinValues converts values to text, separated by spaces.
func (in *Interpreter) joinValues(pos token.Position, values []Value) string {
	words := make([]string, len(values))
	for i, value := range values {
		words[i] = in.toString(pos, value)
	}
	return strings.Join(words, " ")
}

// clone returns a shallow copy of arrays, maps and structs, and the other values
// as they are.
func clone(v Value) Value {
	switch v.kind() {
	case types.Array:
		array := v.asArray()
		return Value{typ: v.typ, ref: array.slice(0, array.length())}
	case types.Struct:
		return structValue(v.typ, slices.Clone(v.asStruct().fields))
	case types.Map:
		duplicate := newMap()
		for entry := v.asMap().first(); entry != nil; entry = v.asMap().after(entry) {
			duplicate.set(entry.key, entry.value)
		}
		return mapValue(v.typ, duplicate)
	}
	return v
}

// best returns the value that comes before all the others in the order defined
// by the operator: the smallest for <, the largest for >. If the values have
// different types, the result has the one in which they are compared.
func (in *Interpreter) best(pos token.Position, operator token.Kind, values []Value) Value {
	result := values[0]
	// Comparing the first value with itself verifies that it can be ordered.
	in.ordered(pos, operator, result, result)
	for _, value := range values[1:] {
		result = in.better(pos, operator, result, value)
	}
	return result
}

// bestOfTwo is the same as best for two values.
func (in *Interpreter) bestOfTwo(pos token.Position, operator token.Kind, x, y Value) Value {
	if x.typ == types.IntType && y.typ == types.IntType { // the most common case
		if compare(operator, y.asInt(), x.asInt()) {
			return y
		}
		return x
	}
	in.ordered(pos, operator, x, x)
	return in.better(pos, operator, x, y)
}

// better compares the best value found so far with another one, and returns the
// best of the two.
func (in *Interpreter) better(pos token.Position, operator token.Kind, result, value Value) Value {
	better := in.ordered(pos, operator, value, result)
	t := commonType(value, result)
	if better {
		result = value
	}
	switch {
	case result.isNumber():
		result = convertNumber(result, t)
	case t != nil: // two strings, of which one can have a declared type
		result.typ = t
	}
	return result
}
