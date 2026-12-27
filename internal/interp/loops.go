package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

func (in *Interpreter) translateFor(n *ast.For) executor {
	init, post, body, label := in.translateInit(n.Init), in.translateInit(n.Post), in.translateBlock(n.Body), n.Label
	condition := func(*frame) bool { return true }
	if n.Condition != nil {
		condition = in.translateCondition(n.Condition)
	}
	var renewed []int
	for _, location := range n.Renewed {
		renewed = append(renewed, location.Index)
	}
	loop := in.hotLoop(n)
	return func(f *frame) outcome {
		init(f)
		for compilable := loop.begin(); ; {
			if compilable && loop.isHot() {
				if loop.complete(f) {
					return outcome{}
				}
				compilable = false
			}
			if !condition(f) {
				return outcome{}
			}
			if o := body(f); o.kind != completed {
				if result, stop := o.afterIteration(label); stop {
					return result
				}
			}
			// Each iteration has its own variables, so that the closures
			// created by the body keep the values of their iteration. The next
			// iteration starts from a copy of the current values. If no function
			// captures a variable, nobody could tell the difference, and there
			// is no copy.
			for _, index := range renewed {
				value := *f.cells[index]
				f.cells[index] = &value
			}
			post(f)
		}
	}
}

func (in *Interpreter) translateForIn(n *ast.ForIn) executor {
	body, label := in.translateBlock(n.Body), n.Label
	first, second := declaration(n.Names[0].Location), declaration(nil)
	hasTwo := len(n.Names) == 2
	if hasTwo {
		second = declaration(n.Names[1].Location)
	}
	loop := in.hotLoop(n)

	if r, isRange := n.Value.(*ast.Range); isRange {
		limits := in.translateRange(r)
		return func(f *frame) outcome {
			low, high := limits(f)
			compilable := loop.begin()
			for i := low; i <= high; i++ {
				if compilable && loop.isHot() {
					if loop.complete(f, intValue(i), intValue(high)) {
						break
					}
					compilable = false
				}
				first(f, intValue(i))
				if o := body(f); o.kind != completed {
					if result, stop := o.afterIteration(label); stop {
						return result
					}
				}
				if i == high {
					// The loop ends here if high is the largest int, since i
					// would wrap around.
					break
				}
			}
			return outcome{}
		}
	}

	collection := in.translate(n.Value)
	return func(f *frame) outcome {
		var result outcome
		values := collection(f)
		compilable := values.kind() == types.Array && loop.begin()
		in.eachValue(n, values, func(single, a, b Value) bool {
			if compilable && loop.isHot() {
				if loop.complete(f, values, a) {
					return false
				}
				compilable = false
			}
			if hasTwo {
				first(f, a)
				second(f, b)
			} else {
				first(f, single)
			}
			var stop bool
			result, stop = body(f).afterIteration(label)
			return !stop
		})
		return result
	}
}

// eachValue calls iterate for each of the values that a "for ... in" statement
// takes from a collection. A loop with one variable needs the value called
// single, one with two variables needs the pair. The loop ends when iterate
// returns false.
func (in *Interpreter) eachValue(n *ast.ForIn, collection Value, iterate func(single, first, second Value) bool) {
	pos := n.Value.Pos()
	if iterator, ok := in.callMetamethod(pos, collection, "__iter"); ok {
		collection = iterator
	}
	switch collection.kind() {
	case types.Array:
		// The length is read at each iteration, because the body may change it.
		array := collection.asArray()
		for i := 0; i < array.length(); i++ {
			element := array.get(i)
			if !iterate(element, intValue(int64(i)), element) {
				break
			}
		}
	case types.String:
		str := collection.asString()
		for i := 0; i < len(str); {
			char := firstCharacter(str[i:])
			if !iterate(stringValue(char), intValue(int64(i)), stringValue(char)) {
				break
			}
			i += len(char)
		}
	case types.Map:
		m := collection.asMap()
		for entry := m.first(); entry != nil; entry = m.after(entry) {
			if !iterate(entry.key, entry.key, entry.value) {
				break
			}
		}
	case types.Channel:
		if len(n.Names) == 2 {
			throw(pos, types.TypeError, "a channel gives only one value for each iteration")
		}
		for {
			received, ok := in.receive(pos, collection.asChannel())
			if !ok || !iterate(received, nilValue, nilValue) {
				break
			}
		}
	case types.Iterator:
		in.iterate(n, collection.asIterator(), func(values []Value) bool {
			return iterate(values[0], values[0], values[len(values)-1])
		})
	case types.Nil:
		throw(pos, types.NilError, "cannot iterate over nil")
	default:
		throw(pos, types.TypeError, "cannot iterate over %s", collection.typeName())
	}
}
