package interp

import (
	"strings"
	"unicode/utf8"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// evaluate computes the value of an expression.
func (in *Interpreter) evaluate(expr ast.Expr, s *scope) Value {
	switch n := expr.(type) {
	case *ast.Ident:
		return lookup(n, s)
	case *ast.IntLit:
		return intValue(n.Value)
	case *ast.FloatLit:
		return floatValue(n.Value)
	case *ast.StringLit:
		return stringValue(n.Value)
	case *ast.Interpolation:
		var text strings.Builder
		for i, value := range n.Values {
			text.WriteString(n.Texts[i])
			text.WriteString(toString(in.evaluate(value, s)))
		}
		text.WriteString(n.Texts[len(n.Texts)-1])
		return stringValue(text.String())
	case *ast.ArrayLit:
		elements := make([]Value, len(n.Elements))
		for i, element := range n.Elements {
			elements[i] = in.evaluate(element, s)
		}
		return arrayValue(elements)
	case *ast.MapLit:
		m := newMap()
		for _, entry := range n.Entries {
			key := checkKey(entry.Key.Pos(), in.evaluate(entry.Key, s))
			m.set(key, in.evaluate(entry.Value, s))
		}
		return mapValue(m)
	case *ast.FunctionLit:
		return functionValue(newFunction("", n, s))
	case *ast.StructLit:
		return in.evaluateStruct(n, s)
	case *ast.TypeExpr:
		return typeValue(in.resolve(n.Type, s))
	case *ast.TypeAssertion:
		value, t := in.evaluate(n.Object, s), in.resolve(n.Type, s)
		if !hasType(value, t) {
			throw(n.Pos(), typeError, "the value is %s, not %v", value.typeName(), t)
		}
		return value
	case *ast.Unary:
		return unaryOperation(n.Pos(), n.Operator, in.evaluate(n.Operand, s))
	case *ast.Binary:
		return in.evaluateBinary(n, s)
	case *ast.Selector:
		return member(n.Pos(), in.evaluate(n.Object, s), n.Name)
	case *ast.Index:
		object := in.evaluate(n.Object, s)
		return getIndex(n.Pos(), object, in.evaluate(n.Key, s))
	case *ast.Slice:
		object := in.evaluate(n.Object, s)
		return getSlice(n.Pos(), object, in.optional(n.Low, s), in.optional(n.High, s))
	default:
		n = expr.(*ast.Call) // the only kind of expression left
		return in.evaluateExactly(1, n.Pos(), []ast.Expr{n}, s)[0]
	}
}

func lookup(name *ast.Ident, s *scope) Value {
	if name.Name == "_" {
		fail(name.Pos(), "_ cannot be used as a value")
	}
	v := s.lookup(name.Name)
	if v == nil {
		fail(name.Pos(), "undefined: %s", name.Name)
	}
	return v.value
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
				throw(call.Pos(), typeError, "the function does not return a value")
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
			if !hasType(value, in.resolve(n.Type, s)) {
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
	throw(pos, typeError, "the function returns %d values, but %d expected", len(values), count)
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
		return in.evaluate(n.Right, s)
	}
	left := in.evaluate(n.Left, s)
	return binaryOperation(n.Pos(), n.Operator, left, in.evaluate(n.Right, s))
}

// logicalOperand evaluates an operand of && or ||.
func (in *Interpreter) logicalOperand(n *ast.Binary, operand ast.Expr, s *scope) bool {
	value := in.evaluate(operand, s)
	if value.kind() != KindBool {
		throw(n.Pos(), typeError, "the operands of %v must be bool, not %s", n.Operator, value.typeName())
	}
	return value.asBool()
}

func newFunction(name string, literal *ast.FunctionLit, s *scope) *Function {
	return &Function{
		name:       name,
		parameters: len(literal.Signature.Parameters),
		variadic:   literal.Signature.Variadic(),
		literal:    literal,
		scope:      s,
	}
}

// call evaluates a function call and returns its results.
func (in *Interpreter) call(n *ast.Call, s *scope) []Value {
	function, arguments := in.prepareCall(n, s)
	return in.invoke(n.Pos(), function, arguments)
}

// prepareCall evaluates the function and the arguments of a call, and verifies
// that they are compatible.
func (in *Interpreter) prepareCall(n *ast.Call, s *scope) (*Function, []Value) {
	callee, receiver := in.evaluateCallee(n.Function, s)
	arguments := in.evaluateList(n.Arguments, s)
	if receiver != nil {
		arguments = append([]Value{*receiver}, arguments...)
	}

	if callee.kind() == KindType {
		callee = functionValue(conversion(callee.asType()))
	}
	if callee.isNil() {
		throw(n.Pos(), nilError, "cannot call nil")
	}
	if callee.kind() != KindFunction {
		throw(n.Pos(), typeError, "cannot call %s", callee.typeName())
	}
	function := callee.asFunction()
	if n.Spread {
		arguments = spread(n.Pos(), function, arguments)
	}
	checkArguments(n.Pos(), function, len(arguments))
	return function, arguments
}

// evaluateCallee evaluates the function of a call. In a call x.f(...), if x has
// no member f but there is a function f, the result is that function, and x is
// returned as its first argument: this is uniform function call syntax.
func (in *Interpreter) evaluateCallee(expr ast.Expr, s *scope) (callee Value, receiver *Value) {
	selector, ok := expr.(*ast.Selector)
	if !ok {
		return in.evaluate(expr, s), nil
	}
	object := in.evaluate(selector.Object, s)
	if !object.isNil() {
		if value, found := findMember(selector.Pos(), object, selector.Name); found {
			return value, nil
		}
		if v := s.lookup(selector.Name); v != nil && v.value.kind() == KindFunction {
			return v.value, &object
		}
	}
	return member(selector.Pos(), object, selector.Name), nil
}

func (in *Interpreter) invoke(pos token.Position, function *Function, arguments []Value) []Value {
	if function.native != nil {
		return function.native(pos, arguments)
	}
	return in.callLoch(pos, function, arguments)
}

// spread replaces the last argument, an array, with its elements.
func spread(pos token.Position, function *Function, arguments []Value) []Value {
	if !function.variadic || len(arguments) != function.parameters {
		throw(pos, typeError, "... can only be used for the variadic parameter of a function")
	}
	last := arguments[len(arguments)-1]
	if last.kind() != KindArray {
		throw(pos, typeError, "the argument followed by ... must be an array, not %s", last.typeName())
	}
	var all []Value
	all = append(all, arguments[:len(arguments)-1]...)
	return append(all, last.asArray().elements...)
}

func checkArguments(pos token.Position, function *Function, count int) {
	name := function.name
	if name == "" {
		name = "the function"
	}
	required := function.parameters
	switch {
	case function.variadic && count < required-1:
		throw(pos, typeError, "%s expects at least %d arguments, not %d", name, required-1, count)
	case !function.variadic && count != required:
		throw(pos, typeError, "%s expects %d arguments, not %d", name, required, count)
	}
}

// callLoch calls a function written in Loch.
func (in *Interpreter) callLoch(pos token.Position, function *Function, arguments []Value) []Value {
	if len(in.calls) == maxCallDepth {
		throw(pos, stackOverflowError, "too many nested function calls")
	}
	name := function.name
	if name == "" {
		name = "fn"
	}
	in.calls = append(in.calls, call{name: name, pos: pos})

	// The parent of the new scope is the one where the function was created,
	// not the one of the caller: the body sees the variables that surround it
	// in the source code.
	s := newScope(function.scope)
	if function.receiverName != "" {
		s.declare(function.receiverName, variable{value: function.receiver})
	}
	for i, parameter := range function.literal.Signature.Parameters {
		var value Value
		if parameter.Variadic {
			value = arrayValue(append([]Value(nil), arguments[i:]...))
		} else {
			value = arguments[i]
		}
		s.declare(parameter.Name, variable{value: value})
	}
	result := in.executeBlock(function.literal.Body, s)

	// If the body throws an exception this line is not reached: see attempt.
	in.calls = in.calls[:len(in.calls)-1]

	// A function without result types that returns a value somewhere always
	// has one result, which is nil if no value is given.
	if function.literal.ReturnsValue && function.literal.Signature.Results == nil && len(result.values) == 0 {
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
