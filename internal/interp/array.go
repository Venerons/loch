package interp

import (
	"cmp"
	"math"
	"slices"

	"github.com/venerons/loch/internal/types"
)

// Array is the object that array values refer to.
//
// The elements are stored in one of two forms, which depends only on their type
// and never changes. In general, they are in values. If their type is int, float,
// byte or bool, however, the type and the reference of each Value would always be
// the same: only the bits are stored, in numbers, which takes a quarter of the
// memory, and the garbage collector does not need to examine them.
//
// Only the functions of this file know this. The others use the methods of Array,
// which do not verify the indices: see checkRange.
type Array struct {
	number  *types.Type // the type of the elements, if they are in numbers; otherwise nil
	numbers []uint64    // see Value.bits
	values  []Value
}

// newArray creates an empty array of type t, with room for some elements.
func newArray(t *types.Type, capacity int) *Array {
	switch t.Element {
	case types.IntType, types.FloatType, types.ByteType, types.BoolType:
		return &Array{number: t.Element, numbers: make([]uint64, 0, capacity)}
	}
	return &Array{values: make([]Value, 0, capacity)}
}

// arrayValue creates an array of type t with the given elements, which must already
// have the type that t requires. The slice cannot be used afterwards.
func arrayValue(t *types.Type, elements []Value) Value {
	array := newArray(t, 0)
	array.replace(elements)
	return Value{typ: t, ref: array}
}

// length returns the number of elements. One of the two slices is always empty.
func (a *Array) length() int { return len(a.numbers) + len(a.values) }

func (a *Array) get(i int) Value {
	if a.number != nil {
		return Value{typ: a.number, bits: a.numbers[i]}
	}
	return a.values[i]
}

// set replaces an element. As for all the methods that receive values, they must
// already have the type of the elements.
func (a *Array) set(i int, value Value) {
	if a.number != nil {
		a.numbers[i] = a.bitsOf(&value)
	} else {
		a.values[i] = value
	}
}

// bitsOf returns the data of a value to be stored in numbers. A value of another
// type, which would become a wrong number, is a mistake of the interpreter.
func (a *Array) bitsOf(value *Value) uint64 {
	if value.typ != a.number {
		panic("a value of type " + value.typeName() + " in an array of " + a.number.String())
	}
	return value.bits
}

// getBits and setBits read and replace the data of an element, if the type of the
// elements is certainly one of those stored in numbers.
func (a *Array) getBits(i int) uint64       { return a.numbers[i] }
func (a *Array) setBits(i int, bits uint64) { a.numbers[i] = bits }

// all returns all the elements. The slice can be the one of the array: it must not
// be modified, and later changes to the array may or may not be visible in it.
func (a *Array) all() []Value {
	if a.number == nil {
		return a.values
	}
	values := make([]Value, len(a.numbers))
	for i, bits := range a.numbers {
		values[i] = Value{typ: a.number, bits: bits}
	}
	return values
}

// replace replaces all the elements. The slice cannot be used afterwards.
func (a *Array) replace(values []Value) {
	if a.number == nil {
		a.values = values
		return
	}
	a.numbers = make([]uint64, len(values))
	for i := range values {
		a.numbers[i] = a.bitsOf(&values[i])
	}
}

// slice returns a new array with a copy of the elements from the index from to
// the index to, excluded.
func (a *Array) slice(from, to int) *Array {
	if a.number != nil {
		return &Array{number: a.number, numbers: slices.Clone(a.numbers[from:to])}
	}
	return &Array{values: slices.Clone(a.values[from:to])}
}

// push adds an element at the end.
func (a *Array) push(value Value) {
	if a.number != nil {
		a.numbers = append(a.numbers, a.bitsOf(&value))
	} else {
		a.values = append(a.values, value)
	}
}

// grow makes room for at least another element, if they are in numbers.
func (a *Array) grow() { a.numbers = slices.Grow(a.numbers, 1) }

// pushAll adds some elements at the end, copying them.
func (a *Array) pushAll(values []Value) {
	if a.number == nil {
		a.values = append(a.values, values...)
		return
	}
	for i := range values {
		a.numbers = append(a.numbers, a.bitsOf(&values[i]))
	}
}

// pushArray adds the elements of another array of the same type at the end.
func (a *Array) pushArray(other *Array) {
	if a.number != other.number {
		panic("the two arrays have elements of different types")
	}
	a.numbers = append(a.numbers, other.numbers...)
	a.values = append(a.values, other.values...)
}

// pushCopies adds the same element many times at the end.
func (a *Array) pushCopies(value Value, count int) {
	if a.number != nil {
		a.numbers = append(a.numbers, slices.Repeat([]uint64{a.bitsOf(&value)}, count)...)
	} else {
		a.values = append(a.values, slices.Repeat([]Value{value}, count)...)
	}
}

// insert adds an element before the one at index i, or at the end if i is the
// length.
func (a *Array) insert(i int, value Value) {
	if a.number != nil {
		a.numbers = slices.Insert(a.numbers, i, a.bitsOf(&value))
	} else {
		a.values = slices.Insert(a.values, i, value)
	}
}

// remove removes an element, and returns it.
func (a *Array) remove(i int) Value {
	value := a.get(i)
	if a.number != nil {
		a.numbers = slices.Delete(a.numbers, i, i+1)
	} else {
		a.values = slices.Delete(a.values, i, i+1)
	}
	return value
}

func (a *Array) clear() { a.numbers, a.values = nil, nil }

func (a *Array) swap(i, j int) {
	if a.number != nil {
		a.numbers[i], a.numbers[j] = a.numbers[j], a.numbers[i]
	} else {
		a.values[i], a.values[j] = a.values[j], a.values[i]
	}
}

func (a *Array) reverse() {
	slices.Reverse(a.numbers)
	slices.Reverse(a.values)
}

// sortNumbers sorts the elements if they are of type int, byte or float.
// Otherwise, it returns false. NaN comes before the other numbers: see compare.
func (a *Array) sortNumbers() bool {
	switch a.number {
	case types.IntType, types.ByteType:
		slices.SortFunc(a.numbers, func(x, y uint64) int { return cmp.Compare(int64(x), int64(y)) })
	case types.FloatType:
		// This keeps the order of 0 and -0, which are equal but can be told apart.
		slices.SortStableFunc(a.numbers, func(x, y uint64) int {
			return cmp.Compare(math.Float64frombits(x), math.Float64frombits(y))
		})
	default:
		return false
	}
	return true
}
