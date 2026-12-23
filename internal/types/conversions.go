package types

import "slices"

// Convertible reports whether the conversion to(x) is allowed for a value of
// type from (SPEC.md, "Conversions"). It may still fail at run time.
func Convertible(from, to *Type) bool {
	if Assignable(from, to) || SameStructure(from, to) {
		return true
	}
	switch {
	case from.Kind == Union:
		return !slices.ContainsFunc(from.Members, func(member *Type) bool { return !Convertible(member, to) })
	case from.Kind == Parameter && from.Variants() != nil:
		return from.everyVariant(func(variant *Type) bool { return Convertible(variant, to) })
	case to.Kind == Parameter:
		return to.everyVariant(func(variant *Type) bool { return Convertible(from, variant) })
	case to.Kind == Optional:
		return Convertible(from, to.Element)
	case from.IsNumeric() && to.IsNumeric():
		return true
	case from.Kind == String:
		return to.Kind == String || to.Kind == Int || to.Kind == Float || to.Kind == Enum ||
			to.Kind == Array && to.Element.Kind == Byte
	case from.Kind == Array && to.Kind == String:
		return from.Element.Kind == Byte
	case from.Kind == Array && to.Kind == Array:
		return Convertible(from.Element, to.Element)
	case from.Kind == Map && to.Kind == Map:
		return Convertible(from.Key, to.Key) && Convertible(from.Element, to.Element)
	case from.IsInteger() && to.Kind == Enum, from.Kind == Enum && to.Kind == Int:
		return true
	case from.Kind == Map && to.Kind == Struct:
		return from.Key.Kind == String
	case from.Kind == Struct && to.Kind == Map:
		return to.Key == StringType && to.Element == AnyType
	}
	return false
}

// SameStructure reports whether two types only differ in their names, like a
// declared type and the type it is defined from.
func SameStructure(a, b *Type) bool {
	if a.Kind != b.Kind || a.Kind == Enum {
		return false
	}
	if a.Kind == Bool || a.Kind == String {
		return true
	}
	x, y := *a, *b
	x.Name, y.Name = "", ""
	return Identical(&x, &y)
}
