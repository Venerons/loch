package interp

import (
	"slices"

	"github.com/venerons/loch/internal/types"
)

// Array is the object that array values refer to.
//
// Only the functions of this file know how the elements are stored. The others
// use its methods, which do not verify the indices: see checkRange.
type Array struct {
	elements []Value
}

// arrayValue creates an array of type t. The elements must already have the type
// that t requires, and the slice cannot be used afterwards.
func arrayValue(t *types.Type, elements []Value) Value {
	return Value{typ: t, ref: &Array{elements: elements}}
}

func (a *Array) length() int { return len(a.elements) }

func (a *Array) get(i int) Value { return a.elements[i] }

// set replaces an element. The value must already have the type of the elements.
func (a *Array) set(i int, value Value) { a.elements[i] = value }

// setBits replaces the data of an element, which must be a number, without
// changing its type.
func (a *Array) setBits(i int, bits uint64) { a.elements[i].bits = bits }

// values returns all the elements. The slice can be the one of the array: it must
// not be modified, and later changes to the array may or may not be visible in it.
func (a *Array) values() []Value { return a.elements }

// replace replaces all the elements. The slice cannot be used afterwards.
func (a *Array) replace(elements []Value) { a.elements = elements }

// slice returns a new array with a copy of the elements from the index from to
// the index to, excluded.
func (a *Array) slice(from, to int) *Array {
	return &Array{elements: slices.Clone(a.elements[from:to])}
}

// push adds an element at the end.
func (a *Array) push(value Value) { a.elements = append(a.elements, value) }

// pushAll adds some elements at the end, copying them.
func (a *Array) pushAll(values []Value) { a.elements = append(a.elements, values...) }

// insert adds an element before the one at index i, or at the end if i is the
// length.
func (a *Array) insert(i int, value Value) { a.elements = slices.Insert(a.elements, i, value) }

// remove removes an element, and returns it.
func (a *Array) remove(i int) Value {
	value := a.elements[i]
	a.elements = slices.Delete(a.elements, i, i+1)
	return value
}

func (a *Array) clear() { a.elements = nil }

func (a *Array) swap(i, j int) { a.elements[i], a.elements[j] = a.elements[j], a.elements[i] }
