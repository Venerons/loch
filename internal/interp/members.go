package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
)

// member returns x.name (SPEC.md, "Selectors").
func member(pos token.Position, x Value, name string) Value {
	if x.isNil() {
		throw(pos, nilError, "cannot access %s: the value is nil", name)
	}
	value, found := findMember(pos, x, name)
	// Reading an entry that does not exist gives nil, which is what findMember
	// has returned.
	if !found && x.kind() != KindMap {
		throw(pos, typeError, "%s has no member %s", x.typeName(), name)
	}
	return value
}

// findMember looks for x.name: a field or method of x, one of the built-in
// members of its type, the entry of a map used as an object, an enumerator of
// an enum type, or a name exported by a module.
func findMember(pos token.Position, x Value, name string) (value Value, found bool) {
	if x.isNil() {
		return nilValue, false
	}
	if method, ok := x.typ.methods[name]; ok {
		return bind(method, x), true
	}
	switch x.kind() {
	case KindStruct:
		return structMember(pos, x, name)
	case KindString:
		return stringMember(x.asString(), name)
	case KindArray:
		return arrayMember(x, name)
	case KindMap:
		if value, found = mapMember(x, name); !found {
			value, found = x.asMap().get(stringValue(name))
		}
		return value, found
	case KindError:
		if name == "message" {
			return method(name, 0, func(token.Position, []Value) []Value {
				return []Value{stringValue(x.asError().message)}
			})
		}
	case KindType:
		t := x.asType()
		for _, member := range t.members {
			if member.Name == name {
				return numberValue(t, member.Value), true
			}
		}
		if t.kind == KindEnum {
			fail(pos, "%v has no enumerator %s", t, name)
		}
	case KindModule:
		exported, found := x.asModule().exports[name]
		if !found {
			fail(pos, "undefined: %s is not exported by %s", name, x.asModule().path)
		}
		return exported.value, true
	}
	return nilValue, false
}

// setMember executes x.name = value.
func setMember(pos token.Position, x Value, name string, value Value) {
	switch x.kind() {
	case KindNil:
		throw(pos, nilError, "cannot assign to %s: the value is nil", name)
	case KindStruct:
		setField(pos, x, name, value)
	case KindMap:
		if _, isBuiltin := mapMember(x, name); isBuiltin {
			throw(pos, typeError, "cannot assign to the built-in member %s: use [%q] for the entry", name, name)
		}
		setIndex(pos, x, stringValue(name), value)
	case KindModule:
		fail(pos, "cannot assign to %s: it belongs to another module", name)
	default:
		throw(pos, typeError, "cannot assign to member %s of %s", name, x.typeName())
	}
}

// method creates the value of a built-in method.
func method(name string, parameters int, native func(token.Position, []Value) []Value) (Value, bool) {
	return functionValue(&Function{name: name, parameters: parameters, native: native}), true
}

func stringMember(s, name string) (value Value, found bool) {
	if name == "length" {
		return intValue(int64(len(s))), true
	}
	return nilValue, false
}

func arrayMember(x Value, name string) (value Value, found bool) {
	a := x.asArray()
	switch name {
	case "length":
		return intValue(int64(len(a.elements))), true
	case "push":
		push := func(pos token.Position, values []Value) []Value {
			for _, value := range values {
				a.elements = append(a.elements, store(pos, value, x.typ.element, "the array"))
			}
			return nil
		}
		return functionValue(&Function{name: name, parameters: 1, variadic: true, native: push}), true
	case "pop":
		return method(name, 0, func(pos token.Position, _ []Value) []Value {
			if len(a.elements) == 0 {
				throw(pos, indexError, "pop on an empty array")
			}
			last := len(a.elements) - 1
			value := a.elements[last]
			a.elements = slices.Delete(a.elements, last, last+1)
			return []Value{value}
		})
	case "insert":
		return method(name, 2, func(pos token.Position, arguments []Value) []Value {
			// Inserting at the end is allowed, hence the + 1.
			i := checkIndex(pos, arguments[0], len(a.elements)+1)
			a.elements = slices.Insert(a.elements, i, store(pos, arguments[1], x.typ.element, "the array"))
			return nil
		})
	case "remove":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			i := checkIndex(pos, arguments[0], len(a.elements))
			value := a.elements[i]
			a.elements = slices.Delete(a.elements, i, i+1)
			return []Value{value}
		})
	case "clear":
		return method(name, 0, func(token.Position, []Value) []Value {
			a.elements = nil
			return nil
		})
	}
	return nilValue, false
}

func mapMember(x Value, name string) (value Value, found bool) {
	m := x.asMap()
	switch name {
	case "length":
		return intValue(int64(m.length())), true
	case "get":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			value, _ := m.get(checkKey(pos, arguments[0]))
			return []Value{value}
		})
	case "set":
		return method(name, 2, func(pos token.Position, arguments []Value) []Value {
			setIndex(pos, x, arguments[0], arguments[1])
			return nil
		})
	case "has":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			_, found := m.get(checkKey(pos, arguments[0]))
			return []Value{boolValue(found)}
		})
	case "delete":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			m.delete(checkKey(pos, arguments[0]))
			return nil
		})
	case "keys":
		return method(name, 0, func(token.Position, []Value) []Value {
			var keys []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				keys = append(keys, entry.key)
			}
			return []Value{arrayOf(x.typ, x.typ.key, keys)}
		})
	case "values":
		return method(name, 0, func(token.Position, []Value) []Value {
			var values []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				values = append(values, entry.value)
			}
			return []Value{arrayOf(x.typ, x.typ.element, values)}
		})
	case "clear":
		return method(name, 0, func(token.Position, []Value) []Value {
			m.clear()
			return nil
		})
	}
	return nilValue, false
}

// arrayOf creates the array of the keys or values of a map. For now, the type
// of a map literal says nothing about its keys: see objectType.
func arrayOf(mapType, element *Type, elements []Value) Value {
	array := arrayValue(elements)
	if mapType != objectType {
		array.typ = &Type{kind: KindArray, element: element}
	}
	return array
}

// checkIndex verifies that index is an integer from 0 to length - 1.
func checkIndex(pos token.Position, index Value, length int) int {
	i := checkInteger(pos, index, "an index")
	if i < 0 || i >= int64(length) {
		throw(pos, indexError, "index %d out of range", i)
	}
	return int(i)
}

// checkInteger verifies that a value is an int or a byte, and returns it. What
// the value is used for appears in the error message.
func checkInteger(pos token.Position, v Value, what string) int64 {
	if !v.isInteger() {
		throw(pos, typeError, "%s must be an int, not %s", what, v.typeName())
	}
	return v.asInt()
}

// checkKey verifies that a value can be the key of a map, and returns it.
func checkKey(pos token.Position, key Value) Value {
	switch key.kind() {
	case KindNil, KindArray, KindMap, KindFunction, KindType, KindModule:
		throw(pos, typeError, "%s cannot be the key of a map", key.typeName())
	case KindFloat:
		if f := key.asFloat(); f != f { // only NaN is different from itself
			throw(pos, conversionError, "NaN cannot be the key of a map")
		}
	}
	return key
}

// getIndex returns x[key].
func getIndex(pos token.Position, x, key Value) Value {
	switch x.kind() {
	case KindString:
		s := x.asString()
		return byteValue(s[checkIndex(pos, key, len(s))])
	case KindArray:
		elements := x.asArray().elements
		return elements[checkIndex(pos, key, len(elements))]
	case KindMap:
		value, _ := x.asMap().get(checkKey(pos, key))
		return value
	case KindNil:
		throw(pos, nilError, "cannot index nil")
	}
	throw(pos, typeError, "cannot index %s", x.typeName())
	return nilValue
}

// setIndex executes x[key] = value.
func setIndex(pos token.Position, x, key, value Value) {
	switch x.kind() {
	case KindArray:
		elements := x.asArray().elements
		index := checkIndex(pos, key, len(elements))
		elements[index] = store(pos, value, x.typ.element, "the array")
	case KindMap:
		checkKey(pos, key)
		if x.typ != objectType { // for which any key is accepted, for now
			key = store(pos, key, x.typ.key, "a key of the map")
		}
		x.asMap().set(key, store(pos, value, x.typ.element, "the map"))
	case KindNil:
		throw(pos, nilError, "cannot index nil")
	case KindString:
		throw(pos, typeError, "strings cannot be modified")
	default:
		throw(pos, typeError, "cannot index %s", x.typeName())
	}
}

// getSlice returns x[low:high].
func getSlice(pos token.Position, x Value, low, high *Value) Value {
	length := 0
	switch x.kind() {
	case KindString:
		length = len(x.asString())
	case KindArray:
		length = len(x.asArray().elements)
	case KindNil:
		throw(pos, nilError, "cannot slice nil")
	default:
		throw(pos, typeError, "cannot slice %s", x.typeName())
	}

	from, to := int64(0), int64(length)
	if low != nil {
		from = checkInteger(pos, *low, "an index")
	}
	if high != nil {
		to = checkInteger(pos, *high, "an index")
	}
	if from < 0 || from > to || to > int64(length) {
		throw(pos, indexError, "slice [%d:%d] out of range with length %d", from, to, length)
	}

	if x.kind() == KindString {
		return Value{typ: x.typ, ref: x.asString()[from:to]}
	}
	return Value{typ: x.typ, ref: &Array{elements: slices.Clone(x.asArray().elements[from:to])}}
}
