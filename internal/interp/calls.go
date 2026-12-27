package interp

import (
	"fmt"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// code is what all the functions created by the same function literal have in
// common.
type code struct {
	literal *ast.FunctionLit
	body    executor // nil until the first call: see bodyOf
	// cells contains the parameters that are used by inner functions, and must
	// be moved to a cell.
	cells []int
	// free contains the frames of the calls that have ended, to be used again.
	// Nothing refers to them anymore, since the variables used by inner
	// functions are elsewhere. This makes calls much faster, because Go has less
	// memory to allocate and to release.
	free []*frame
}

// codeOf returns the code of a function literal.
func (in *Interpreter) codeOf(literal *ast.FunctionLit) *code {
	c := in.codes[literal]
	if c == nil {
		c = &code{literal: literal}
		for i, location := range literal.Parameters {
			if location.Kind == ast.Cell {
				c.cells = append(c.cells, i)
			}
		}
		in.codes[literal] = c
	}
	return c
}

// bodyOf returns the executor of the body of a function.
func (in *Interpreter) bodyOf(function *Function) executor {
	c := function.code
	if c.body == nil {
		if c.body = in.compiled(function); c.body == nil {
			c.body = in.translateBlock(c.literal.Body)
		}
	}
	return c.body
}

// newFrame returns the frame for a call to a function that has this code. Its
// first variables are the parameters, which the caller must set.
func (c *code) newFrame(function *Function) *frame {
	if last := len(c.free) - 1; last >= 0 {
		f := c.free[last]
		c.free = c.free[:last]
		f.function = function
		return f
	}
	return newFrame(c.literal.Frame, function)
}

// release makes the frame of a call that has ended available to others. The
// frames of iterator functions are never released, because the call ends before
// the execution of the body. Neither are those of the functions that throw an
// exception, which Go takes care of.
func (f *frame) release() {
	c := f.function.code
	if c.literal.Yields > 0 {
		return
	}
	clear(f.locals)
	clear(f.cells)
	f.result, f.results = nilValue, nil
	c.free = append(c.free, f)
}

// invocation is a function call ready to be executed: the arguments have been
// evaluated and verified.
type invocation struct {
	function  *Function
	frame     *frame  // for functions written in Loch: it contains the arguments
	arguments []Value // for functions implemented in Go
}

// callee is the function of a call, before its arguments are evaluated.
type callee struct {
	value Value
	// In a call x.f(...), object is the value of x, if role is not noObject.
	object Value
	role   objectRole
}

type objectRole uint8

const (
	noObject       objectRole = iota
	firstArgument             // f is a function, and x is its first argument
	methodReceiver            // f is a method of x, written in Loch
)

// translateCall returns a function that evaluates the function and the
// arguments of a call.
func (in *Interpreter) translateCall(n *ast.Call) func(f *frame) invocation {
	pos, instance, spread := n.Pos(), n.Instance, n.Spread
	calleeOf := in.translateCallee(n.Function)
	arguments := in.translateArguments(n.Arguments)
	count := len(n.Arguments)
	return func(f *frame) invocation {
		c := calleeOf(f)
		if c.value.kind() != types.Function {
			// The arguments are evaluated even if the call is not possible.
			list := arguments(f, make([]Value, 0, count))
			if c.value.isNil() {
				throw(pos, types.NilError, "cannot call nil")
			}
			method := in.metamethod(c.value, "__call")
			if method == nil {
				throw(pos, types.TypeError, "cannot call %s", c.value.typeName())
			}
			return in.prepare(pos, method, list, spread)
		}

		function := c.value.asFunction()
		// In x.f(...), if x is dynamic, the instance is that of the function f,
		// but x may have a member f, which is not generic.
		if function.generic != nil && function.instance == nil {
			function = in.instantiate(pos, function, instance, false, f)
		}
		if function.code == nil || function.typ.Variadic || spread {
			list := make([]Value, 0, count+1)
			switch c.role {
			case firstArgument:
				list = append(list, c.object)
			case methodReceiver:
				function = bind(function, c.object).asFunction()
			}
			return in.prepare(pos, function, arguments(f, list), spread)
		}

		// This is the most common case: the values of the arguments go directly
		// where the function expects its parameters.
		called := function.code.newFrame(function)
		first := 0 // the index of the first parameter
		if c.role == methodReceiver {
			called.locals[0], first = c.object, 1
		} else if function.isMethod {
			called.locals[0], first = function.receiver, 1
		}
		list := called.locals[:first]
		if c.role == firstArgument {
			list = append(list, c.object)
		}
		// If there are more arguments than variables, append moves them to a new
		// array, but then the call is wrong.
		list = arguments(f, list)
		checkArguments(pos, function, list[first:])
		called.moveToCells()
		return invocation{function: function, frame: called}
	}
}

// moveToCells moves the parameters used by inner functions to their cells.
func (f *frame) moveToCells() {
	for _, i := range f.function.code.cells {
		value := f.locals[i]
		f.cells[i] = &value
	}
}

// prepare returns the call of a function with the given arguments.
func (in *Interpreter) prepare(pos token.Position, function *Function, arguments []Value, isSpread bool) invocation {
	if isSpread {
		arguments = spread(pos, function, arguments)
	}
	checkArguments(pos, function, arguments)
	return newInvocation(function, arguments)
}

// newInvocation returns the call of a function with arguments that have already
// been verified.
func newInvocation(function *Function, arguments []Value) invocation {
	if function.code == nil {
		return invocation{function: function, arguments: arguments}
	}
	return invocation{function: function, frame: newCallFrame(function, arguments)}
}

// newCallFrame returns the frame for a call to a function written in Loch, with
// arguments that have already been verified, which are copied.
func newCallFrame(function *Function, arguments []Value) *frame {
	f := function.code.newFrame(function)
	parameters := f.locals
	if function.isMethod {
		parameters[0] = function.receiver
		parameters = parameters[1:]
	}
	if t := function.typ; t.Variadic {
		last := len(t.Parameters) - 1
		rest := types.ArrayOf(t.Parameters[last])
		array := newArray(rest, 0)
		array.pushAll(arguments[last:])
		parameters[last] = Value{typ: rest, ref: array}
		arguments = arguments[:last]
	}
	copy(parameters, arguments)
	f.moveToCells()
	return f
}

// translateCallee returns a function that evaluates the function of a call. In
// a call x.f(...), if x has no member f but there is a function f, the result is
// that function, and x is its first argument: this is uniform function call
// syntax.
func (in *Interpreter) translateCallee(expr ast.Expr) func(f *frame) callee {
	selector, ok := expr.(*ast.Selector)
	if !ok || selector.Static != nil {
		value := in.translate(expr)
		return func(f *frame) callee { return callee{value: value(f)} }
	}

	pos, name, location := selector.Pos(), selector.Name, selector.Location
	object := in.translate(selector.Object)
	member := func(f *frame) callee {
		x := object(f)
		if selector.Uniform {
			// The actual type of x may have a member with the same name, if its
			// static type is an interface or a union: it must be ignored.
			function := in.variable(location, f)
			if function == nil {
				failUndeclared(pos, name)
			}
			return callee{value: *function, object: x, role: firstArgument}
		}
		if method := in.directMethod(x, name); method != nil {
			return callee{value: functionValue(method), object: x, role: methodReceiver}
		}
		if value, found := in.findMember(pos, x, name); found {
			return callee{value: value}
		}
		if function := in.variable(location, f); function != nil && function.kind() == types.Function {
			return callee{value: *function, object: x, role: firstArgument}
		}
		return callee{value: in.member(pos, x, name)}
	}
	if !mayBeModule(selector.Object) {
		return member
	}
	return func(f *frame) callee {
		if v := moduleMember(selector, f); v != nil {
			return callee{value: v.value}
		}
		return member(f)
	}
}

// directMethod returns the method that a value has for its declared type, if it
// can be called without creating a function that remembers the receiver: see
// bind. In the other cases the result is nil, and findMember must be used.
func (in *Interpreter) directMethod(x Value, name string) *Function {
	if x.isNil() || x.typ.Instance != nil {
		return nil
	}
	method := in.methods[x.typ][name]
	if method == nil || method.code == nil {
		return nil
	}
	return method
}

// results executes a call and returns its results.
func (in *Interpreter) results(pos token.Position, call invocation) []Value {
	if call.frame == nil {
		in.current.native = call.function
		return call.function.native(pos, call.arguments)
	}
	f := call.frame
	in.run(pos, f)
	var results []Value
	switch count := len(call.function.typ.Results); {
	case count == 1:
		results = []Value{f.result}
	case count > 1:
		results = f.results
	}
	f.release()
	return results
}

// execute executes a call, ignoring its results.
func (in *Interpreter) execute(pos token.Position, call invocation) {
	if call.frame == nil {
		in.results(pos, call)
		return
	}
	in.run(pos, call.frame)
	call.frame.release()
}

// result executes a call that must have exactly one result, and returns it. The
// position called user is that of what requires a single result.
func (in *Interpreter) result(pos token.Position, call invocation, user token.Position) Value {
	if call.frame != nil && len(call.function.typ.Results) == 1 {
		// Unlike results, this does not need to create a slice.
		f := call.frame
		in.run(pos, f)
		value := f.result
		f.release()
		return value
	}
	results := in.results(pos, call)
	checkResults(pos, results)
	checkCount(user, results, 1)
	return results[0]
}

// checkResults verifies that a call used as a value has some results.
func checkResults(pos token.Position, results []Value) {
	if len(results) == 0 {
		throw(pos, types.TypeError, "the function does not return a value")
	}
}

// checkCount verifies the number of results of a call. The parser has already
// counted the expressions, when there are several.
func checkCount(pos token.Position, values []Value, count int) {
	if len(values) != count {
		throw(pos, types.TypeError, "the function returns %d values, but %d expected", len(values), count)
	}
}

// invoke calls a function from the Go code of the interpreter. The arguments
// must have been verified.
func (in *Interpreter) invoke(pos token.Position, function *Function, arguments []Value) []Value {
	return in.results(pos, newInvocation(function, arguments))
}

// spread replaces the last argument, an array, with its elements.
func spread(pos token.Position, function *Function, arguments []Value) []Value {
	if !function.typ.Variadic || len(arguments) != len(function.typ.Parameters) {
		throw(pos, types.TypeError, "... can only be used for the variadic parameter of a function")
	}
	last := arguments[len(arguments)-1]
	if last.kind() != types.Array {
		throw(pos, types.TypeError, "the argument followed by ... must be an array, not %s", last.typeName())
	}
	return slices.Concat(arguments[:len(arguments)-1], last.asArray().all())
}

// checkArguments compares the arguments of a call with the parameters of the
// function, and converts them if necessary.
func checkArguments(pos token.Position, function *Function, arguments []Value) {
	parameters := function.typ.Parameters
	switch required, count := len(parameters), len(arguments); {
	case function.typ.Variadic && count < required-1:
		throw(pos, types.TypeError, "%s expects at least %d arguments, not %d", function.description(), required-1, count)
	case !function.typ.Variadic && count != required:
		throw(pos, types.TypeError, "%s expects %d arguments, not %d", function.description(), required, count)
	}
	for i, argument := range arguments {
		// The extra arguments of a variadic function belong to the last
		// parameter.
		t := parameters[min(i, len(parameters)-1)]
		if argument.typ == t || t == types.AnyType {
			continue // the most common cases
		}
		value, ok := conform(argument, t)
		if !ok {
			throwNotStorable(pos, argument, t, fmt.Sprintf("argument %d of %s", i+1, function.description()))
		}
		arguments[i] = value
	}
}

// description returns the name of the function for error messages.
func (f *Function) description() string {
	if f.name == "" {
		return "the function"
	}
	return f.name
}

// displayName returns the name of a function in stack traces.
func (function *Function) displayName() string {
	if function.name == "" {
		return "fn"
	}
	return function.name
}

func throwTooManyCalls(pos token.Position) {
	throw(pos, types.StackOverflowError, "too many nested function calls")
}

// run executes a function written in Loch, whose frame contains the arguments.
// The results are left in the frame.
func (in *Interpreter) run(pos token.Position, f *frame) {
	if len(in.current.calls) == maxCallDepth {
		throwTooManyCalls(pos)
	}
	function := f.function
	name := function.displayName()
	if function.code.literal.Yields > 0 {
		f.result = in.newIterator(name, f)
		return
	}
	in.current.calls = append(in.current.calls, call{name: name, pos: pos})
	in.bodyOf(function)(f)
	// If the body throws an exception this line is not reached: see attempt.
	in.current.calls = in.current.calls[:len(in.current.calls)-1]
}
