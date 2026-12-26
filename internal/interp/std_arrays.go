package interp

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// maxFilledLength limits the arrays created by filled, for the same reason as
// maxStringLength.
const maxFilledLength = 1 << 26

// arrayFunctions returns most of the functions of std/arrays: the others are in
// fixedArrayFunctions. They are all declared, and described, in the file
// arrays.loch of the package stdlib.
func (in *Interpreter) arrayFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"sort": func(pos token.Position, arguments []Value) []Value {
			array := arguments[0].asArray()
			array.elements = in.sorted(pos, array.elements)
			return nil
		},
		"sort_by": func(pos token.Position, arguments []Value) []Value {
			array := arguments[0].asArray()
			array.elements = in.sortedBy(pos, arguments[0], arguments[1])
			return nil
		},
		"sort_with": func(pos token.Position, arguments []Value) []Value {
			array := arguments[0].asArray()
			array.elements = in.sortedWith(pos, array.elements, arguments[1])
			return nil
		},
		"sorted": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			return in.sorted(pos, arguments[0].asArray().elements)
		}),
		"sorted_by": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			return in.sortedBy(pos, arguments[0], arguments[1])
		}),
		"sorted_with": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			return in.sortedWith(pos, arguments[0].asArray().elements, arguments[1])
		}),
		"reverse": func(_ token.Position, arguments []Value) []Value {
			slices.Reverse(arguments[0].asArray().elements)
			return nil
		},
		"reversed": in.arrayResult(func(_ token.Position, arguments []Value) []Value {
			elements := slices.Clone(arguments[0].asArray().elements)
			slices.Reverse(elements)
			return elements
		}),

		"shuffle": func(_ token.Position, arguments []Value) []Value {
			in.shuffle(arguments[0].asArray().elements)
			return nil
		},
		"shuffled": in.arrayResult(func(_ token.Position, arguments []Value) []Value {
			elements := slices.Clone(arguments[0].asArray().elements)
			in.shuffle(elements)
			return elements
		}),
		"random_item": func(pos token.Position, arguments []Value) []Value {
			elements := arguments[0].asArray().elements
			if len(elements) == 0 {
				throw(pos, types.ArgumentError, "cannot choose an item of an empty array")
			}
			return []Value{elements[in.random.IntN(len(elements))]}
		},

		"find": func(pos token.Position, arguments []Value) []Value {
			for x := range elementsOf(arguments[0]) {
				if in.callback(pos, arguments[1], x).asBool() {
					return []Value{x}
				}
			}
			return []Value{nilValue}
		},
		"count": func(pos token.Position, arguments []Value) []Value {
			count := 0
			for x := range elementsOf(arguments[0]) {
				if in.callback(pos, arguments[1], x).asBool() {
					count++
				}
			}
			return []Value{intValue(int64(count))}
		},
		"some": func(pos token.Position, arguments []Value) []Value {
			for x := range elementsOf(arguments[0]) {
				if in.callback(pos, arguments[1], x).asBool() {
					return []Value{boolValue(true)}
				}
			}
			return []Value{boolValue(false)}
		},
		"every": func(pos token.Position, arguments []Value) []Value {
			for x := range elementsOf(arguments[0]) {
				if !in.callback(pos, arguments[1], x).asBool() {
					return []Value{boolValue(false)}
				}
			}
			return []Value{boolValue(true)}
		},

		"filter": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			var kept []Value
			for x := range elementsOf(arguments[0]) {
				if in.callback(pos, arguments[1], x).asBool() {
					kept = append(kept, x)
				}
			}
			return kept
		}),
		"without_nil": in.arrayResult(func(_ token.Position, arguments []Value) []Value {
			return slices.DeleteFunc(slices.Clone(arguments[0].asArray().elements), Value.isNil)
		}),
		"map_all": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			changed := make([]Value, 0, len(arguments[0].asArray().elements))
			for x := range elementsOf(arguments[0]) {
				changed = append(changed, in.callback(pos, arguments[1], x))
			}
			return changed
		}),
		"reduce": func(pos token.Position, arguments []Value) []Value {
			result := arguments[1]
			for x := range elementsOf(arguments[0]) {
				result = in.callback(pos, arguments[2], result, x)
			}
			return []Value{result}
		},
		"unique": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			var kept []Value
			seen := newMap()
			for x := range elementsOf(arguments[0]) {
				if _, found := seen.get(checkKey(pos, x)); !found {
					seen.set(x, nilValue)
					kept = append(kept, x)
				}
			}
			return kept
		}),
		"group_by": func(pos token.Position, arguments []Value) []Value {
			t := in.resultType() // map[K][]T
			groups := newMap()
			for x := range elementsOf(arguments[0]) {
				key := checkKey(pos, in.callback(pos, arguments[1], x))
				group, found := groups.get(key)
				if !found {
					group = arrayValue(t.Element, nil)
					groups.set(key, group)
				}
				array := group.asArray()
				array.elements = append(array.elements, x)
			}
			return []Value{mapValue(t, groups)}
		},
		"concat": in.arrayResult(func(_ token.Position, arguments []Value) []Value {
			return concatenate(arguments)
		}),
		"flatten": in.arrayResult(func(_ token.Position, arguments []Value) []Value {
			return concatenate(arguments[0].asArray().elements)
		}),
		"filled": in.arrayResult(func(pos token.Position, arguments []Value) []Value {
			length := arguments[0].asInt()
			if length < 0 || length > maxFilledLength {
				throw(pos, types.ArgumentError, "cannot create an array of %d elements", length)
			}
			return slices.Repeat(arguments[1:], int(length))
		}),
	}
}

// fixedArrayFunctions returns the functions of std/arrays that are often called in
// a loop and do not call other functions. For those that do, the way in which they
// are called makes little difference.
func (in *Interpreter) fixedArrayFunctions() map[string]fixedFunction {
	return map[string]fixedFunction{
		"has": func(pos token.Position, array, item, _ Value) Value {
			return boolValue(in.position(pos, array, item) >= 0)
		},
		"position": func(pos token.Position, array, item, _ Value) Value {
			if index := in.position(pos, array, item); index >= 0 {
				return intValue(int64(index))
			}
			return nilValue
		},
	}
}

// arrayResult completes a function that returns the elements of a new array.
func (in *Interpreter) arrayResult(f nativeFunction) nativeFunction {
	return func(pos token.Position, arguments []Value) []Value {
		t := in.resultType()
		return []Value{arrayValue(t, f(pos, arguments))}
	}
}

// resultType returns the type of the result of the function of the library that
// has just been called: for example []string, if it is a call of map_all with a
// function that returns strings. It must be used before calling other functions.
//
// The type cannot always be found by looking at the arguments: the result of
// filled(3, x) is a []any if x is a variable of type any, whatever its value.
func (in *Interpreter) resultType() *types.Type {
	return in.current.native.typ.Results[0]
}

// callback calls a function received as an argument, and returns its result.
// The checker, or checkArguments, has verified that its type is exactly the
// required one, so neither the arguments nor the result need to be checked.
//
// This is called for each element of an array. A function written in Loch only
// needs a copy of the arguments in its frame, so Go can keep the slice on the
// stack, without allocating memory. One written in Go could keep the slice, and
// receives its own.
func (in *Interpreter) callback(pos token.Position, function Value, arguments ...Value) Value {
	call := invocation{function: function.asFunction()}
	if call.function.code != nil {
		call.frame = newCallFrame(call.function, arguments)
	} else {
		call.arguments = slices.Clone(arguments)
	}
	return in.result(pos, call, pos)
}

// elementsOf returns the elements of an array one by one. Like the for statement
// of Loch, it reads the length at each step, because the functions called in the
// meantime may modify the array.
func elementsOf(array Value) iter.Seq[Value] {
	return func(yield func(Value) bool) {
		a := array.asArray()
		for i := 0; i < len(a.elements); i++ {
			if !yield(a.elements[i]) {
				return
			}
		}
	}
}

// position returns the index of the first element equal to a value, or -1.
func (in *Interpreter) position(pos token.Position, array, item Value) int {
	index := 0
	for x := range elementsOf(array) {
		if in.equal(pos, x, item) {
			return index
		}
		index++
	}
	return -1
}

// concatenate returns the elements of all the given arrays.
func concatenate(arrays []Value) []Value {
	var elements []Value
	for _, array := range arrays {
		elements = append(elements, array.asArray().elements...)
	}
	return elements
}

// shuffle puts some elements in a random order.
func (in *Interpreter) shuffle(elements []Value) {
	in.random.Shuffle(len(elements), func(i, j int) {
		elements[i], elements[j] = elements[j], elements[i]
	})
}

// sorted returns a sorted copy of some elements.
func (in *Interpreter) sorted(pos token.Position, elements []Value) []Value {
	elements = slices.Clone(elements)
	var t *types.Type // that all the elements have, or nil
	for i, element := range elements {
		if i > 0 && element.typ != t {
			t = nil
			break
		}
		t = element.typ
	}
	compare := in.comparison(pos, t)
	if t == types.IntType || t == types.StringType {
		// Nobody can tell the difference between two equal elements, so a faster
		// algorithm, which can exchange them, gives the same result.
		slices.SortFunc(elements, compare)
	} else {
		slices.SortStableFunc(elements, compare)
	}
	return elements
}

// sortedBy returns a copy of the elements of an array, sorted by the key that a
// function gives to each one.
func (in *Interpreter) sortedBy(pos token.Position, array, key Value) []Value {
	type item struct{ key, element Value }
	var items []item
	var t *types.Type // that all the keys have, or nil
	for x := range elementsOf(array) {
		k := in.callback(pos, key, x)
		if len(items) == 0 {
			t = k.typ
		} else if k.typ != t {
			t = nil
		}
		items = append(items, item{k, x})
	}
	compare := in.comparison(pos, t)
	slices.SortStableFunc(items, func(x, y item) int { return compare(x.key, y.key) })
	elements := make([]Value, len(items))
	for i, item := range items {
		elements[i] = item.element
	}
	return elements
}

// sortedWith returns a copy of some elements, sorted with a function that compares
// two of them.
func (in *Interpreter) sortedWith(pos token.Position, elements []Value, function Value) []Value {
	elements = slices.Clone(elements)
	slices.SortStableFunc(elements, func(x, y Value) int {
		return cmp.Compare(in.callback(pos, function, x, y).asInt(), 0)
	})
	return elements
}

// comparison returns the function that compares values to sort them, given the type
// that they all have, or nil if there is none. For the most common types, it does
// not need to examine the types of the values, as compare does each time.
func (in *Interpreter) comparison(pos token.Position, t *types.Type) func(x, y Value) int {
	switch t {
	case types.IntType:
		return func(x, y Value) int { return cmp.Compare(x.asInt(), y.asInt()) }
	case types.FloatType:
		return func(x, y Value) int { return cmp.Compare(x.asFloat(), y.asFloat()) }
	case types.StringType:
		return func(x, y Value) int { return strings.Compare(x.asString(), y.asString()) }
	}
	return func(x, y Value) int { return in.compare(pos, x, y) }
}

// compare returns a negative number if x < y, a positive one if x > y, and 0 if
// neither is true. Unlike the operators, it puts NaN before the other numbers:
// a sorting algorithm requires that every pair of elements has an order.
func (in *Interpreter) compare(pos token.Position, x, y Value) int {
	if t := commonType(x, y); t != nil {
		switch t.Kind {
		case types.String:
			return strings.Compare(x.asString(), y.asString())
		case types.Float:
			return cmp.Compare(x.asFloat(), y.asFloat())
		}
		return cmp.Compare(x.asInt(), y.asInt())
	}
	// Enums, types with the metamethod __compare, and values that cannot be
	// compared, for which ordered throws an exception.
	switch {
	case in.ordered(pos, token.Less, x, y):
		return -1
	case in.ordered(pos, token.Greater, x, y):
		return 1
	}
	return 0
}
