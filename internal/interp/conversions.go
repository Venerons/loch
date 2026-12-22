package interp

import (
	"math"
	"slices"
	"strconv"

	"github.com/venerons/loch/internal/token"
)

// conversion returns the function that converts its argument to a type, so that
// T(x) can be executed as an ordinary call.
func conversion(t *Type) *Function {
	return &Function{
		name:       t.String(),
		parameters: 1,
		native: func(pos token.Position, arguments []Value) []Value {
			return []Value{convert(pos, arguments[0], t)}
		},
	}
}

// convert implements the conversions T(x) (SPEC.md, "Conversions").
func convert(pos token.Position, v Value, t *Type) Value {
	from := v.kind()
	switch {
	case t.kind == KindOptional && !v.isNil() && !hasType(v, t):
		return convert(pos, v, t.element)

	case v.isNumber() && isNumeric(t.kind):
		if f := v.asFloat(); from == KindFloat && t.kind != KindFloat && !isInt64(math.Trunc(f)) {
			throw(pos, conversionError, "%s is too large for %v", formatFloat(f), t)
		}
		return convertNumber(v, t)

	case from == KindString && (t.kind == KindInt || t.kind == KindFloat):
		return parseNumber(pos, v.asString(), t)

	case from == KindString && t.kind == KindString:
		return Value{typ: t, ref: v.ref}

	case from == KindString && t.kind == KindArray && t.element.kind == KindByte:
		s := v.asString()
		elements := make([]Value, len(s))
		for i := range len(s) {
			elements[i] = numberValue(t.element, int64(s[i]))
		}
		return Value{typ: t, ref: &Array{elements: elements}}

	case from == KindArray && t.kind == KindString:
		var bytes []byte
		for _, element := range v.asArray().elements {
			b, ok := assignable(element, byteType)
			if !ok {
				throw(pos, conversionError, "cannot convert an array containing %s to %v", element.typeName(), t)
			}
			bytes = append(bytes, byte(b.asInt()))
		}
		return Value{typ: t, ref: string(bytes)}

	case from == KindArray && t.kind == KindArray:
		// Always a new array, even if the type is the same.
		elements := make([]Value, len(v.asArray().elements))
		for i, element := range v.asArray().elements {
			elements[i] = convert(pos, element, t.element)
		}
		return Value{typ: t, ref: &Array{elements: elements}}

	case v.isInteger() && t.kind == KindEnum:
		for _, member := range t.members {
			if member.Value == v.asInt() {
				return numberValue(t, member.Value)
			}
		}
		throw(pos, conversionError, "%v has no enumerator with value %d", t, v.asInt())

	case from == KindEnum && t.kind == KindInt:
		return numberValue(t, v.asInt())

	case from == t.kind && (from == KindBool || from == KindFunction),
		from == KindStruct && t.kind == KindStruct && sameFields(v.typ, t):
		// Between a declared type and the type it is defined from.
		return Value{typ: t, bits: v.bits, ref: v.ref}

	case from == KindMap && t.kind == KindStruct:
		return objectToStruct(pos, v.asMap(), t)

	case from == KindStruct && t.kind == KindMap && identical(t.key, stringType) && t.element == anyType:
		object := newMap()
		for i, f := range v.typ.fields {
			object.set(stringValue(f.name), v.asStruct().fields[i])
		}
		return Value{typ: t, ref: object}
	}

	result, ok := assignable(v, t)
	switch {
	case !ok && v.isNil():
		throw(pos, nilError, "cannot convert nil to %v", t)
	case !ok && t.kind == KindString:
		throw(pos, typeError, "cannot convert %s to %v: use tostring", v.typeName(), t)
	case !ok:
		throw(pos, typeError, "cannot convert %s to %v", v.typeName(), t)
	}
	if t.kind == KindMap {
		// The same map, seen as a value of another type.
		result.typ = t
	}
	return result
}

// sameFields reports whether two struct types have the same fields.
func sameFields(a, b *Type) bool {
	return slices.EqualFunc(a.fields, b.fields, func(x, y field) bool {
		return x.name == y.name && x.embedded == y.embedded && identical(x.typ, y.typ)
	})
}

func isNumeric(kind Kind) bool {
	return kind == KindInt || kind == KindFloat || kind == KindByte
}

// isInt64 reports whether a float without fractional part can be an int.
func isInt64(f float64) bool {
	return f >= -(1<<63) && f < 1<<63 // false also for NaN
}

// convertNumber converts a number to a numeric type. The fractional part is
// lost if the type is not float, as are the bits that do not fit in a byte.
func convertNumber(v Value, t *Type) Value {
	switch {
	case t.kind == KindFloat:
		return Value{typ: t, bits: math.Float64bits(v.asFloat())}
	case v.kind() == KindFloat:
		return numberValue(t, int64(v.asFloat()))
	}
	return numberValue(t, v.asInt())
}

func parseNumber(pos token.Position, s string, t *Type) Value {
	if t.kind == KindInt {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return numberValue(t, i)
		}
	} else if f, err := strconv.ParseFloat(s, 64); err == nil {
		return Value{typ: t, bits: math.Float64bits(f)}
	}
	throw(pos, conversionError, "cannot convert %q to %v", s, t)
	return nilValue
}

// objectToStruct creates a struct from the entries of an object, converting
// each of them to the type of the field with the same name.
func objectToStruct(pos token.Position, object *Map, t *Type) Value {
	fields := make([]Value, len(t.fields))
	for i, f := range t.fields {
		entry, found := object.get(stringValue(f.name))
		if !found {
			if f.typ.kind != KindAny {
				throw(pos, conversionError, "cannot convert the object to %v: there is no entry %s", t, f.name)
			}
			continue
		}
		fields[i] = convertEntry(pos, entry, t, f)
	}
	return structValue(t, fields)
}

// convertEntry converts the entry of an object to the type of a field. Any
// error becomes a ConversionError that also mentions the field.
func convertEntry(pos token.Position, entry Value, t *Type, f field) Value {
	defer func() {
		if r := recover(); r != nil {
			exception, ok := r.(*Exception)
			if !ok {
				panic(r)
			}
			message := exception.value.asError().message
			throw(pos, conversionError, "field %s of %v: %s", f.name, t, message)
		}
	}()
	return convert(pos, entry, f.typ)
}
