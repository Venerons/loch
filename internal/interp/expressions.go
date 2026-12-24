package interp

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// evaluate computes the value of an expression.
func (in *Interpreter) evaluate(expr ast.Expr, s *scope) Value {
	switch n := expr.(type) {
	case *ast.Ident:
		return lookup(n, s).value
	case *ast.IntLit:
		if n.Static == types.IntType {
			return intValue(n.Value) // the most common case
		}
		return in.numericLiteral(intValue(n.Value), n.Static)
	case *ast.FloatLit:
		return in.numericLiteral(floatValue(n.Value), n.Static)
	case *ast.StringLit:
		return stringValue(n.Value)
	case *ast.Interpolation:
		var text strings.Builder
		for i, value := range n.Values {
			text.WriteString(n.Texts[i])
			text.WriteString(in.toString(value.Pos(), in.evaluate(value, s)))
		}
		text.WriteString(n.Texts[len(n.Texts)-1])
		return stringValue(text.String())
	case *ast.ArrayLit:
		t := in.actual(n.Static)
		elements := make([]Value, len(n.Elements))
		for i, element := range n.Elements {
			elements[i] = store(element.Pos(), in.evaluate(element, s), t.Element, "the array")
		}
		return arrayValue(t, elements)
	case *ast.MapLit:
		m := mapValue(in.actual(n.Static), newMap())
		for _, entry := range n.Entries {
			key := in.evaluate(entry.Key, s)
			in.setIndex(entry.Key.Pos(), m, key, in.evaluate(entry.Value, s))
		}
		return m
	case *ast.FunctionLit:
		return functionValue(in.newFunction("", n, s))
	case *ast.StructLit:
		return in.evaluateStruct(n, s)
	case *ast.TypeAssertion:
		value, t := in.evaluate(n.Object, s), in.actual(n.Static)
		if !hasType(value, t) {
			throw(n.Pos(), types.TypeError, "the value is %s, not %v", value.typeName(), t)
		}
		return value
	case *ast.TypeTest:
		return boolValue(hasType(in.evaluate(n.Value, s), in.actual(n.Static)))
	case *ast.Unary:
		return in.unaryOperation(n.Pos(), n.Operator, in.evaluate(n.Operand, s))
	case *ast.Binary:
		return in.evaluateBinary(n, s)
	case *ast.IfExpr:
		return in.evaluateIf(n, s)
	case *ast.Selector:
		if n.Static != nil {
			return numberValue(n.Static, n.Static.Enumerator(n.Name).Value)
		}
		if v := moduleMember(n, s); v != nil {
			return v.value
		}
		return in.member(n.Pos(), in.evaluate(n.Object, s), n.Name)
	case *ast.OptionalChain:
		inner, ok := in.enterChain(n, s)
		if !ok {
			return nilValue
		}
		return in.evaluate(n.Rest, inner)
	case *ast.Present:
		return s.lookup(presentName).value
	case *ast.Index:
		if n.Instance != nil {
			return in.instantiate(in.evaluate(n.Object, s), n.Instance)
		}
		object := in.evaluate(n.Object, s)
		return in.getIndex(n.Pos(), object, in.evaluate(n.Key, s))
	case *ast.Slice:
		object := in.evaluate(n.Object, s)
		return getSlice(n.Pos(), object, in.optional(n.Low, s), in.optional(n.High, s))
	case *ast.Spawn:
		return in.spawn(n, false, s)
	default:
		n = expr.(*ast.Call) // the only kind of expression left
		return in.evaluateExactly(1, n.Pos(), []ast.Expr{n}, s)[0]
	}
}

// presentName is the name of the variable that contains the object of a chain
// object?.rest while the rest is evaluated. No variable of the program can have
// this name.
const presentName = "?."

// enterChain evaluates the object of a chain, and returns the scope in which the
// rest must be evaluated. If the object is nil, ok is false.
func (in *Interpreter) enterChain(n *ast.OptionalChain, s *scope) (inner *scope, ok bool) {
	object := in.evaluate(n.Object, s)
	if object.isNil() {
		return nil, false
	}
	inner = newScope(s)
	in.declare(presentName, types.AnyType, object, inner)
	return inner, true
}

func (in *Interpreter) evaluateIf(n *ast.IfExpr, s *scope) Value {
	if n.Init != nil {
		s = newScope(s)
		in.execute(n.Init, s)
	}
	branch := n.Else
	if in.condition(n.Condition, s) {
		branch = n.Then
	}
	// The branches can have different types, such as int and float.
	return store(branch.Pos(), in.evaluate(branch, s), in.actual(n.Static), "the result of the if expression")
}

// numericLiteral returns the value of a numeric literal of the given type.
func (in *Interpreter) numericLiteral(v Value, t *types.Type) Value {
	if t = in.actual(t); t.IsNumeric() {
		return convertNumber(v, t)
	}
	return v // a type parameter that stands for any
}

// lookup returns the variable that a name refers to.
func lookup(name *ast.Ident, s *scope) *variable {
	v := s.lookup(name.Name)
	if v == nil {
		// The checker has verified that the declaration exists.
		fail(name.Pos(), "%s is used before its declaration is executed", name.Name)
	}
	return v
}

// moduleMember returns the variable that a selector refers to if it has the form
// module.name, and nil otherwise.
func moduleMember(n *ast.Selector, s *scope) *variable {
	name, ok := n.Object.(*ast.Ident)
	if !ok {
		return nil
	}
	if v := s.lookup(name.Name); v != nil && v.module != nil {
		return v.module.exports[n.Name]
	}
	return nil
}

// optional evaluates an expression that may be missing.
func (in *Interpreter) optional(expr ast.Expr, s *scope) *Value {
	if expr == nil {
		return nil
	}
	value := in.evaluate(expr, s)
	return &value
}

// evaluateList evaluates a list of expressions. If the list is a single call,
// the result contains all the values returned by the function: this is how
// "return f()" and "g(f())" pass them on.
func (in *Interpreter) evaluateList(list []ast.Expr, s *scope) []Value {
	if len(list) == 1 {
		if call, ok := list[0].(*ast.Call); ok {
			values := in.call(call, s)
			if len(values) == 0 {
				throw(call.Pos(), types.TypeError, "the function does not return a value")
			}
			return values
		}
	}
	values := make([]Value, len(list))
	for i, expr := range list {
		values[i] = in.evaluate(expr, s)
	}
	return values
}

// evaluateExactly is like evaluateList, but requires a given number of values.
func (in *Interpreter) evaluateExactly(count int, pos token.Position, list []ast.Expr, s *scope) []Value {
	if len(list) == 1 && count == 2 {
		// The form "value, ok = x.(T)" does not throw.
		if n, isAssertion := list[0].(*ast.TypeAssertion); isAssertion {
			value := in.evaluate(n.Object, s)
			if !hasType(value, in.actual(n.Static)) {
				return []Value{nilValue, boolValue(false)}
			}
			return []Value{value, boolValue(true)}
		}
	}
	values := in.evaluateList(list, s)
	if len(values) == count {
		return values
	}
	// The parser has already counted the expressions, so the problem is the
	// number of values returned by a call.
	throw(pos, types.TypeError, "the function returns %d values, but %d expected", len(values), count)
	return nil
}

// evaluateRange returns the first and last integer of a range. If the range is
// empty, high is less than low.
func (in *Interpreter) evaluateRange(r *ast.Range, s *scope) (low, high int64) {
	low = checkInteger(r.Pos(), in.evaluate(r.Low, s), "the start of a range")
	high = checkInteger(r.Pos(), in.evaluate(r.High, s), "the end of a range")
	if r.HalfOpen {
		if high <= low {
			return 0, -1 // empty; high - 1 could wrap around
		}
		high--
	}
	return low, high
}

func (in *Interpreter) evaluateBinary(n *ast.Binary, s *scope) Value {
	// These operators evaluate the right operand only if needed.
	switch n.Operator {
	case token.AndAnd:
		return boolValue(in.logicalOperand(n, n.Left, s) && in.logicalOperand(n, n.Right, s))
	case token.OrOr:
		return boolValue(in.logicalOperand(n, n.Left, s) || in.logicalOperand(n, n.Right, s))
	case token.Coalesce:
		if left := in.evaluate(n.Left, s); !left.isNil() {
			return left
		}
		return store(n.Right.Pos(), in.evaluate(n.Right, s), in.actual(n.Static), "the result of ??")
	}
	left := in.evaluate(n.Left, s)
	return in.binaryOperation(n.Pos(), n.Operator, left, in.evaluate(n.Right, s))
}

// logicalOperand evaluates an operand of && or ||.
func (in *Interpreter) logicalOperand(n *ast.Binary, operand ast.Expr, s *scope) bool {
	value := in.evaluate(operand, s)
	if value.kind() != types.Bool {
		throw(n.Pos(), types.TypeError, "the operands of %v must be bool, not %s", n.Operator, value.typeName())
	}
	return value.asBool()
}

func (in *Interpreter) newFunction(name string, literal *ast.FunctionLit, s *scope) *Function {
	in.created++
	return &Function{
		name: name, typ: in.actual(literal.Static), instance: in.instance(),
		literal: literal, scope: s, created: in.created,
	}
}

// call evaluates a function call and returns its results.
func (in *Interpreter) call(n *ast.Call, s *scope) []Value {
	if t := in.actual(n.Static); t != nil {
		switch t.Kind {
		case types.Channel:
			var capacity *Value
			if len(n.Arguments) > 0 {
				capacity = in.optional(n.Arguments[0], s)
			}
			return []Value{newChannel(n.Pos(), t, capacity)}
		case types.Mutex:
			return []Value{{typ: t, ref: &Mutex{}}}
		}
		return []Value{convert(n.Pos(), in.evaluate(n.Arguments[0], s), t)}
	}
	function, arguments := in.prepareCall(n, s)
	return in.invoke(n.Pos(), function, arguments)
}

// prepareCall evaluates the function and the arguments of a call, and verifies
// that they are compatible.
func (in *Interpreter) prepareCall(n *ast.Call, s *scope) (*Function, []Value) {
	callee, receiver := in.evaluateCallee(n.Function, s)
	// In x.f(...), if x is dynamic, the instance is that of the function f, but x
	// may have a member f.
	if n.Instance != nil && callee.kind() == types.Function && callee.asFunction().typ == n.Instance.Generic.Type {
		callee = in.instantiate(callee, n.Instance)
	}
	arguments := in.evaluateList(n.Arguments, s)
	if receiver != nil {
		arguments = append([]Value{*receiver}, arguments...)
	}

	if callee.isNil() {
		throw(n.Pos(), types.NilError, "cannot call nil")
	}
	if method := in.metamethod(callee, "__call"); method != nil {
		callee = functionValue(method)
	}
	if callee.kind() != types.Function {
		throw(n.Pos(), types.TypeError, "cannot call %s", callee.typeName())
	}
	function := callee.asFunction()
	if n.Spread {
		arguments = spread(n.Pos(), function, arguments)
	}
	checkArguments(n.Pos(), function, arguments)
	return function, arguments
}

// evaluateCallee evaluates the function of a call. In a call x.f(...), if x has
// no member f but there is a function f, the result is that function, and x is
// returned as its first argument: this is uniform function call syntax.
func (in *Interpreter) evaluateCallee(expr ast.Expr, s *scope) (callee Value, receiver *Value) {
	selector, ok := expr.(*ast.Selector)
	if !ok || moduleMember(selector, s) != nil {
		return in.evaluate(expr, s), nil
	}
	object := in.evaluate(selector.Object, s)
	if selector.Uniform {
		// The actual type of x may have a member with the same name, if its
		// static type is an interface or a union: it must be ignored.
		return s.lookup(selector.Name).value, &object
	}
	if value, found := in.findMember(selector.Pos(), object, selector.Name); found {
		return value, nil
	}
	if v := s.lookup(selector.Name); v != nil && v.value.kind() == types.Function {
		return v.value, &object
	}
	return in.member(selector.Pos(), object, selector.Name), nil
}

func (in *Interpreter) invoke(pos token.Position, function *Function, arguments []Value) []Value {
	if function.native != nil {
		in.current.native = function
		return function.native(pos, arguments)
	}
	return in.callLoch(pos, function, arguments)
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
	return slices.Concat(arguments[:len(arguments)-1], last.asArray().elements)
}

// checkArguments compares the arguments of a call with the parameters of the
// function, and converts them if necessary.
func checkArguments(pos token.Position, function *Function, arguments []Value) {
	name := function.name
	if name == "" {
		name = "the function"
	}
	parameters := function.typ.Parameters
	switch required, count := len(parameters), len(arguments); {
	case function.typ.Variadic && count < required-1:
		throw(pos, types.TypeError, "%s expects at least %d arguments, not %d", name, required-1, count)
	case !function.typ.Variadic && count != required:
		throw(pos, types.TypeError, "%s expects %d arguments, not %d", name, required, count)
	}
	for i, argument := range arguments {
		// The extra arguments of a variadic function belong to the last
		// parameter.
		t := parameters[min(i, len(parameters)-1)]
		if t != types.AnyType {
			arguments[i] = store(pos, argument, t, "argument %d of %s", i+1, name)
		}
	}
}

// callLoch calls a function written in Loch.
func (in *Interpreter) callLoch(pos token.Position, function *Function, arguments []Value) []Value {
	if len(in.current.calls) == maxCallDepth {
		throw(pos, types.StackOverflowError, "too many nested function calls")
	}
	name := function.name
	if name == "" {
		name = "fn"
	}
	in.current.calls = append(in.current.calls, call{
		name: name, pos: pos, results: function.typ.Results, instance: function.instance,
	})

	// The parent of the new scope is the one where the function was created,
	// not the one of the caller: the body sees the variables that surround it
	// in the source code.
	s := newScope(function.scope)
	s.created = function.created
	if function.receiverName != "" {
		in.declare(function.receiverName, function.receiver.typ, function.receiver, s)
	}
	for i, parameter := range function.literal.Signature.Parameters {
		t := function.typ.Parameters[i]
		if parameter.Variadic {
			t = types.ArrayOf(t)
			in.declare(parameter.Name, t, arrayValue(t, slices.Clone(arguments[i:])), s)
		} else {
			in.declare(parameter.Name, t, arguments[i], s)
		}
	}
	if function.literal.Yields > 0 {
		iterator := in.newIterator(name, function, s)
		in.current.calls = in.current.calls[:len(in.current.calls)-1]
		return []Value{iterator}
	}
	result := in.executeBlock(function.literal.Body, s)

	// If the body throws an exception this line is not reached: see attempt.
	in.current.calls = in.current.calls[:len(in.current.calls)-1]

	// A function without result types that returns a value somewhere always
	// has one result, which is nil if no value is given.
	if len(result.values) == 0 && len(function.typ.Results) > 0 {
		return []Value{nilValue}
	}
	return result.values
}

// firstCharacter returns the first character of a string that is not empty. A
// byte that is not valid UTF-8 counts as a character.
func firstCharacter(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
}
