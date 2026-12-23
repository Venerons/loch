package interp

import (
	"iter"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Iterator is the object that iterator values refer to: a call to an iterator
// function, which is executed a little at a time. The function is usually written
// in Loch, but the library also has some written in Go.
//
// Between one value and the next, the function must remember the point it has
// reached. For this interpreter, that is the state of a Go stack, so the body
// needs a stack of its own. The function iter.Pull of Go provides it: next
// executes the body until it calls yield, and stop makes that call return false.
// The two stacks take turns, as with tasks, but the switch is much faster.
type Iterator struct {
	name     string          // of the function
	instance *types.Instance // of the function: see Function.instance
	typ      *types.Type
	body     func(it *Iterator)

	// These are nil until the iterator is advanced for the first time, so that
	// an iterator that is never used costs nothing.
	next func() ([]Value, bool)
	stop func()
	// yield suspends the body after producing some values. It returns false if
	// the iterator has been closed in the meantime.
	yield func([]Value) bool

	running bool
	ended   bool
	thrown  *Exception // by the body, during the current step
}

// newIterator creates the result of a call to an iterator function written in
// Loch. The scope contains the arguments.
func (in *Interpreter) newIterator(name string, function *Function, s *scope) Value {
	t := in.actual(function.literal.Iterator)
	return Value{typ: t, ref: &Iterator{name: name, instance: function.instance, typ: t, body: func(*Iterator) {
		in.executeBlock(function.literal.Body, s)
	}}}
}

// iteratorFunction returns an iterator function written in Go. The body receives
// the position of the call and its arguments, and a function that suspends it
// after producing a value; when this returns false, the body must end.
func (in *Interpreter) iteratorFunction(name string, body func(pos token.Position, arguments []Value, yield func(Value) bool)) nativeFunction {
	return func(pos token.Position, arguments []Value) []Value {
		t := in.resultType()
		return []Value{{typ: t, ref: &Iterator{name: name, typ: t, body: func(it *Iterator) {
			body(pos, arguments, func(value Value) bool { return it.yield([]Value{value}) })
		}}}}
	}
}

// advance executes the body of an iterator until it produces the next values. If
// ok is false, the iterator is over.
func (in *Interpreter) advance(pos token.Position, it *Iterator) (values []Value, ok bool) {
	if it.ended {
		return nil, false
	}
	in.enter(pos, it, func() {
		if it.next == nil {
			it.next, it.stop = iter.Pull(func(yield func([]Value) bool) {
				it.yield = yield
				it.thrown = in.attempt(func() { it.body(it) })
			})
		}
		values, ok = it.next()
	})
	if !ok {
		it.end()
	}
	return values, ok
}

// closeIterator ends an iterator before its natural end. If the body is
// suspended at a yield, that is where it ends, as with a return statement: the
// calls it has deferred are executed.
func (in *Interpreter) closeIterator(pos token.Position, it *Iterator) {
	switch {
	case it.ended:
	case it.next == nil: // the body has not started
		it.end()
	default:
		in.enter(pos, it, it.stop)
		it.end()
	}
}

// end records that an iterator is over, and forgets what is no longer needed.
func (it *Iterator) end() {
	*it = Iterator{name: it.name, typ: it.typ, ended: true}
}

// enter executes a step of the body of an iterator.
//
// In the list of the functions being executed, the body appears as if it had
// been called by whoever advances the iterator, and only during the step. Since
// yield can only be used directly in the body, when the step ends there are no
// other calls after it.
func (in *Interpreter) enter(pos token.Position, it *Iterator, step func()) {
	if it.running {
		throw(pos, types.IteratorError, "the iterator is already running")
	}
	t := in.current
	if len(t.calls) == maxCallDepth {
		throw(pos, types.StackOverflowError, "too many nested function calls")
	}
	depth, base := len(t.calls), t.base
	t.calls = append(t.calls, call{name: it.name, pos: pos, instance: it.instance, iterator: it})
	t.base = depth
	it.running = true
	completed := false
	defer func() {
		it.running = false
		t.calls, t.base = t.calls[:depth], base
		if !completed { // the program has been terminated: see suspend
			it.end()
		}
	}()

	step()
	completed = true
	if thrown := it.thrown; thrown != nil {
		it.end()
		panic(thrown)
	}
}

// yield executes a yield statement.
func (in *Interpreter) yield(n *ast.Yield, s *scope) outcome {
	it := in.current.calls[len(in.current.calls)-1].iterator
	values := in.evaluateExactly(len(it.typ.Results), n.Pos(), n.Values, s)
	for i, t := range it.typ.Results {
		values[i] = store(n.Values[min(i, len(n.Values)-1)].Pos(), values[i], t, "the iterator")
	}
	if !it.yield(values) {
		return outcome{kind: returned}
	}
	return outcome{}
}

// iterate executes a "for ... in" statement on an iterator. The body returns
// false to end the loop.
func (in *Interpreter) iterate(n *ast.ForIn, it *Iterator, body func(values []Value) bool) {
	pos := n.Value.Pos()
	switch count := len(it.typ.Results); {
	case count == 1 && len(n.Names) == 2:
		throw(pos, types.TypeError, "the iterator gives only one value for each iteration")
	case count == 2 && len(n.Names) == 1:
		throw(pos, types.TypeError, "the iterator gives two values for each iteration")
	}
	thrown := in.attempt(func() {
		for {
			values, ok := in.advance(pos, it)
			if !ok || !body(values) {
				break
			}
		}
	})
	// However the loop has ended, so has the iterator. As with defer, an
	// exception thrown now replaces the previous one. The iterator can only be
	// running if another task is advancing it.
	if thrown == nil || !it.running {
		in.closeIterator(pos, it)
	}
	if thrown != nil {
		panic(thrown)
	}
}

// nextValues implements the function next: it returns the next values of an
// iterator, or nil if it is over, and whether there are any.
func (in *Interpreter) nextValues(pos token.Position, v Value) []Value {
	switch v.kind() {
	case types.Iterator:
	case types.Nil:
		throw(pos, types.NilError, "next requires an iterator, not nil")
	default:
		throw(pos, types.TypeError, "next requires an iterator, not %s", v.typeName())
	}
	it := v.asIterator()
	values, ok := in.advance(pos, it)
	if !ok {
		values = make([]Value, len(it.typ.Results)) // nil
	}
	return append(slices.Clone(values), boolValue(ok))
}

func (in *Interpreter) iteratorMember(x Value, name string) (value Value, found bool) {
	if name != "close" {
		return nilValue, false
	}
	return builtinMethod(x, name, func(pos token.Position, _ []Value) []Value {
		in.closeIterator(pos, x.asIterator())
		return nil
	})
}
