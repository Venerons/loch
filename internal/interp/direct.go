package interp

import (
	"fmt"
	"math"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// This file contains the operations that are direct, because the checker has
// found out the types of the operands: nothing remains to be decided during the
// execution. Between two int, for example, x + y is just an addition in Go,
// while in general binaryOperation must examine both values to discover what to
// do.
//
// The operands are computed by functions that return a Go value, such as an
// int64, instead of a Value. In x*x + y*y, only the final result becomes a Value.
//
// Most operands are local variables and literals, as in i < 10. They are read by
// the operation itself or by a function of their own, instead of calling the one
// that computes any expression. There are no other combinations, because they do
// not make programs faster enough to be worth their code.

// direct is a function that computes an expression whose type is known.
type direct[T any] func(f *frame) T

// translateInt translates an expression whose type is int or byte.
func (in *Interpreter) translateInt(expr ast.Expr) direct[int64] {
	if n, ok := expr.(*ast.Binary); ok && n.Operands == types.IntType {
		if operation := in.directInteger(n); operation != nil {
			return operation
		}
	}
	if index, ok := localVariable(expr); ok {
		return func(f *frame) int64 { return f.locals[index].verifiedInt() }
	}
	value := in.translate(expr)
	return func(f *frame) int64 { v := value(f); return v.verifiedInt() }
}

// verifiedInt returns the value of an int or byte, and verifies that it is one.
// The functions for the other types would notice a value of the wrong type, but
// the bits of a float, for example, would give a wrong result. The receiver is a
// pointer because this is faster than copying the value.
func (v *Value) verifiedInt() int64 {
	if v.typ != types.IntType && v.typ != types.ByteType {
		panic("the checker has recorded a wrong type: " + v.typeName() + " instead of int")
	}
	return int64(v.bits)
}

// localVariable returns the index of the local variable denoted by an
// expression. It returns false if the expression is something else.
func localVariable(expr ast.Expr) (index int, ok bool) {
	if n, isName := expr.(*ast.Ident); isName && n.Location != nil && n.Location.Kind == ast.Local {
		return n.Location.Index, true
	}
	return 0, false
}

// literal returns the value of a numeric literal whose type is int or float. It
// returns false if the expression is something else.
func literal(expr ast.Expr) (value Value, ok bool) {
	switch n := expr.(type) {
	case *ast.IntLit:
		if n.Static == types.IntType || n.Static == types.FloatType {
			return convertNumber(intValue(n.Value), n.Static), true
		}
	case *ast.FloatLit:
		if n.Static == types.FloatType {
			return floatValue(n.Value), true
		}
	}
	return nilValue, false
}

// translateFloat translates an expression whose type is one of the predeclared
// numeric types, and converts its value to float.
func (in *Interpreter) translateFloat(expr ast.Expr) direct[float64] {
	if n, ok := expr.(*ast.Binary); ok && n.Operands == types.FloatType {
		if operation := in.directFloat(n); operation != nil {
			return operation
		}
	}
	if index, ok := localVariable(expr); ok {
		return func(f *frame) float64 { return f.locals[index].asFloat() }
	}
	value := in.translate(expr)
	return func(f *frame) float64 { return value(f).asFloat() }
}

// translateString translates an expression whose type is string.
func (in *Interpreter) translateString(expr ast.Expr) direct[string] {
	value := in.translate(expr)
	return func(f *frame) string { return value(f).asString() }
}

// translateDirect translates a binary operation if it is direct. Otherwise, it
// returns nil.
func (in *Interpreter) translateDirect(n *ast.Binary) evaluator {
	if condition := in.directCondition(n); condition != nil {
		return conditionValue(condition)
	}
	switch n.Operands {
	case types.IntType:
		if operation := in.directInteger(n); operation != nil {
			return func(f *frame) Value { return intValue(operation(f)) }
		}
	case types.FloatType:
		if operation := in.directFloat(n); operation != nil {
			return func(f *frame) Value { return floatValue(operation(f)) }
		}
	case types.StringType:
		if n.Operator == token.Plus {
			left, right := in.translateString(n.Left), in.translateString(n.Right)
			return func(f *frame) Value { return stringValue(left(f) + right(f)) }
		}
	}
	return nil
}

// directInteger translates an operation between two integers whose result is an
// int. It returns nil for the comparisons.
func (in *Interpreter) directInteger(n *ast.Binary) direct[int64] {
	if isComparison(n.Operator) {
		return nil
	}
	pos, operator := n.Pos(), n.Operator
	left, right := in.translateInt(n.Left), in.translateInt(n.Right)
	if value, ok := literal(n.Right); ok {
		constant := value.verifiedInt()
		if operation := arithmeticWithConstant(operator, left, constant); operation != nil {
			return operation
		}
		switch {
		case operator == token.Slash && constant != 0:
			return func(f *frame) int64 { return left(f) / constant }
		case operator == token.Percent && constant != 0:
			return func(f *frame) int64 { return left(f) % constant }
		}
	}
	if operation := directArithmetic(operator, left, right); operation != nil {
		return operation
	}
	return func(f *frame) int64 {
		x := left(f)
		return integerOperation(pos, operator, x, right(f))
	}
}

// directFloat translates an operation between two numbers whose result is a
// float. It returns nil for the comparisons.
func (in *Interpreter) directFloat(n *ast.Binary) direct[float64] {
	if isComparison(n.Operator) {
		return nil
	}
	left, right := in.translateFloat(n.Left), in.translateFloat(n.Right)
	if value, ok := literal(n.Right); ok {
		constant := value.asFloat()
		if n.Operator == token.Slash {
			return func(f *frame) float64 { return left(f) / constant }
		}
		return arithmeticWithConstant(n.Operator, left, constant)
	}
	if n.Operator == token.Slash {
		return func(f *frame) float64 { return left(f) / right(f) }
	}
	return directArithmetic(n.Operator, left, right)
}

// directArithmetic returns the operations that are the same for int and float,
// and nil for the others.
func directArithmetic[T int64 | float64](operator token.Kind, left, right direct[T]) direct[T] {
	switch operator {
	case token.Plus:
		return func(f *frame) T { return left(f) + right(f) }
	case token.Minus:
		return func(f *frame) T { return left(f) - right(f) }
	case token.Star:
		return func(f *frame) T { return left(f) * right(f) }
	}
	return nil
}

// arithmeticWithConstant is directArithmetic for a constant right operand.
func arithmeticWithConstant[T int64 | float64](operator token.Kind, left direct[T], right T) direct[T] {
	switch operator {
	case token.Plus:
		return func(f *frame) T { return left(f) + right }
	case token.Minus:
		return func(f *frame) T { return left(f) - right }
	case token.Star:
		return func(f *frame) T { return left(f) * right }
	}
	return nil
}

func isComparison(operator token.Kind) bool {
	switch operator {
	case token.Equal, token.NotEqual, token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		return true
	}
	return false
}

// directCondition translates an expression whose value is certainly a bool, if
// it can be computed directly. Otherwise, it returns nil.
func (in *Interpreter) directCondition(expr ast.Expr) direct[bool] {
	switch n := expr.(type) {
	case *ast.TypeTest:
		value, static := in.translate(n.Value), n.Static
		return func(f *frame) bool { return hasType(value(f), f.actual(static)) }
	case *ast.Unary:
		if n.Operator == token.Not && n.Static == types.BoolType {
			operand := in.translateCondition(n.Operand)
			return func(f *frame) bool { return !operand(f) }
		}
	case *ast.Binary:
		return in.directBinaryCondition(n)
	}
	return nil
}

// conditionValue returns the evaluator of a condition used as a value.
func conditionValue(condition direct[bool]) evaluator {
	return func(f *frame) Value { return boolValue(condition(f)) }
}

// directBinaryCondition is directCondition for the comparisons, && and ||.
func (in *Interpreter) directBinaryCondition(n *ast.Binary) direct[bool] {
	if n.Operands == types.BoolType {
		left, right := in.translateCondition(n.Left), in.translateCondition(n.Right)
		switch n.Operator {
		case token.AndAnd:
			return func(f *frame) bool { return left(f) && right(f) }
		case token.OrOr:
			return func(f *frame) bool { return left(f) || right(f) }
		case token.Equal:
			return func(f *frame) bool { return left(f) == right(f) }
		case token.NotEqual:
			return func(f *frame) bool { return left(f) != right(f) }
		}
	}
	if !isComparison(n.Operator) {
		return nil
	}
	constant, isConstant := literal(n.Right)
	switch n.Operands {
	case types.IntType, types.ByteType:
		if isConstant {
			return comparisonWithConstant(n.Operator, in.translateInt(n.Left), constant.verifiedInt())
		}
		return directComparison(n.Operator, in.translateInt(n.Left), in.translateInt(n.Right))
	case types.FloatType:
		if isConstant {
			return comparisonWithConstant(n.Operator, in.translateFloat(n.Left), constant.asFloat())
		}
		return directComparison(n.Operator, in.translateFloat(n.Left), in.translateFloat(n.Right))
	case types.StringType:
		return directComparison(n.Operator, in.translateString(n.Left), in.translateString(n.Right))
	}
	return nil
}

// directComparison returns a comparison between two operands of the same type.
func directComparison[T int64 | float64 | string](operator token.Kind, left, right direct[T]) direct[bool] {
	switch operator {
	case token.Equal:
		return func(f *frame) bool { return left(f) == right(f) }
	case token.NotEqual:
		return func(f *frame) bool { return left(f) != right(f) }
	case token.Less:
		return func(f *frame) bool { return left(f) < right(f) }
	case token.LessEqual:
		return func(f *frame) bool { return left(f) <= right(f) }
	case token.Greater:
		return func(f *frame) bool { return left(f) > right(f) }
	default:
		return func(f *frame) bool { return left(f) >= right(f) }
	}
}

// comparisonWithConstant is directComparison for a constant right operand.
func comparisonWithConstant[T int64 | float64](operator token.Kind, left direct[T], right T) direct[bool] {
	switch operator {
	case token.Equal:
		return func(f *frame) bool { return left(f) == right }
	case token.NotEqual:
		return func(f *frame) bool { return left(f) != right }
	case token.Less:
		return func(f *frame) bool { return left(f) < right }
	case token.LessEqual:
		return func(f *frame) bool { return left(f) <= right }
	case token.Greater:
		return func(f *frame) bool { return left(f) > right }
	default:
		return func(f *frame) bool { return left(f) >= right }
	}
}

// directField returns a function that finds the field x.name of a struct, and the
// type of the values it can contain. The result is nil if the type of x is not
// a struct with this field.
func directField(n *ast.Selector) func(x Value) (*Value, *types.Type) {
	t := n.ObjectType
	if t == nil || t.Kind != types.Struct || t.Metamethod("__length") != nil && n.Name == "length" {
		return nil
	}
	member := t.Member(n.Name)
	if member == nil || !member.IsField {
		return nil
	}
	// The field can belong to an embedded struct: see owner.
	for _, index := range member.Path {
		t = t.Fields[index].Type
	}
	index := fieldIndex(t, n.Name)
	return func(x Value) (*Value, *types.Type) {
		if len(member.Path) > 0 {
			x = owner(x, member)
		}
		// In a generic function, the type of x is an instance of t: its fields
		// have other types, but the same positions.
		return &x.asStruct().fields[index], x.typ.Fields[index].Type
	}
}

// directFieldUpdate translates x.name op= value, if the field and the operation
// have the same type, int or float. Otherwise, it returns nil.
//
// The result has then the type of the field, so there is nothing to verify or to
// convert, and only the bits of the field change.
func (in *Interpreter) directFieldUpdate(n *ast.Update) executor {
	target, ok := n.Target.(*ast.Selector)
	if !ok || n.Operands == nil {
		return nil
	}
	field := directField(target)
	if field == nil || target.ObjectType.Member(target.Name).Type != n.Operands {
		return nil
	}
	pos, operator, object := n.Pos(), n.Operator, in.translate(target.Object)

	// The current value is read before evaluating the other operand, which may
	// change it. The field is then found again, because the operand may also
	// replace the embedded struct that contains it.
	switch n.Operands {
	case types.IntType:
		value := in.translateInt(n.Value)
		return func(f *frame) outcome {
			x := object(f)
			current, _ := field(x)
			result := integerOperation(pos, operator, current.verifiedInt(), value(f))
			current, _ = field(x)
			current.bits = uint64(result)
			return outcome{}
		}
	case types.FloatType:
		if _, ok := floatOperation(operator, 1, 1); !ok {
			return nil
		}
		value := in.translateFloat(n.Value)
		return func(f *frame) outcome {
			x := object(f)
			current, _ := field(x)
			result, _ := floatOperation(operator, current.asFloat(), value(f))
			current, _ = field(x)
			current.bits = math.Float64bits(result)
			return outcome{}
		}
	}
	return nil
}

// directElementUpdate translates x[key] op= value, if x is an array whose elements
// have the same type as the operation, int or float, and the index is direct.
// Otherwise, it returns nil. It is like directFieldUpdate.
func (in *Interpreter) directElementUpdate(n *ast.Update) executor {
	target, ok := n.Target.(*ast.Index)
	if !ok || n.Operands == nil {
		return nil
	}
	index := in.directIndex(target)
	if index == nil || target.ObjectType.Element != n.Operands {
		return nil
	}
	pos, operator, object := n.Pos(), n.Operator, in.translate(target.Object)
	place := target.Pos()

	// The operand may also add or remove elements: the index is then verified
	// again, and the elements can be elsewhere in memory.
	switch n.Operands {
	case types.IntType:
		value := in.translateInt(n.Value)
		return func(f *frame) outcome {
			array := object(f).asArray()
			i := index(f)
			current := array.elements[checkRange(place, i, len(array.elements))].verifiedInt()
			result := integerOperation(pos, operator, current, value(f))
			array.elements[checkRange(place, i, len(array.elements))].bits = uint64(result)
			return outcome{}
		}
	case types.FloatType:
		if _, ok := floatOperation(operator, 1, 1); !ok {
			return nil
		}
		value := in.translateFloat(n.Value)
		return func(f *frame) outcome {
			array := object(f).asArray()
			i := index(f)
			current := array.elements[checkRange(place, i, len(array.elements))].asFloat()
			result, _ := floatOperation(operator, current, value(f))
			array.elements[checkRange(place, i, len(array.elements))].bits = math.Float64bits(result)
			return outcome{}
		}
	}
	return nil
}

// directMember returns a function that computes x.name, given the value of x, if
// it is a field of a struct or the length of a string or of an array. Otherwise,
// it returns nil.
func directMember(n *ast.Selector) func(x Value) Value {
	if field := directField(n); field != nil {
		return func(x Value) Value { value, _ := field(x); return *value }
	}
	t := n.ObjectType
	if t == nil || n.Name != "length" || t.Member("length") != nil || t.Metamethod("__length") != nil {
		return nil
	}
	switch t.Kind {
	case types.String:
		return func(x Value) Value { return intValue(int64(len(x.asString()))) }
	case types.Array:
		return func(x Value) Value { return intValue(int64(len(x.asArray().elements))) }
	}
	return nil
}

// directIndex translates the key of x[key], if x is certainly an array and the
// key an int or a byte. Otherwise, it returns nil.
func (in *Interpreter) directIndex(n *ast.Index) direct[int64] {
	if n.ObjectType == nil || n.ObjectType.Kind != types.Array {
		return nil
	}
	if n.KeyType != types.IntType && n.KeyType != types.ByteType {
		return nil
	}
	return in.translateInt(n.Key)
}

// directCall translates a call to a fixedFunction, if it is certain which one is
// called: a predeclared function, one of the standard library, or a method that
// all the arrays or all the maps have. In the other cases, it returns nil. The
// checker has verified that the result is used only if there is one.
func (in *Interpreter) directCall(n *ast.Call) evaluator {
	if n.Spread {
		return nil
	}
	if n.Native != nil {
		function, t := in.fixedFunctions[n.Native.Module][n.Native.Name], n.Native.Static
		if n.Instance != nil {
			t = n.Instance.Type
		}
		arguments := n.Arguments
		if selector, ok := n.Function.(*ast.Selector); ok && selector.Uniform {
			arguments = slices.Concat([]ast.Expr{selector.Object}, arguments)
		}
		return in.fixedCall(n, function, arguments, t.Parameters, 1)
	}

	selector, ok := n.Function.(*ast.Selector)
	if !ok || selector.ObjectType == nil {
		return nil
	}
	t, name := selector.ObjectType, selector.Name
	var method fixedFunction
	switch t.Kind {
	case types.Array:
		method = arrayMethod(name)
	case types.Map:
		method = mapMethod(name)
	}
	if method == nil || t.Member(name) != nil { // a declared type can have its own
		return nil
	}
	// The object is the first argument of the function, but the errors do not
	// count it.
	arguments := slices.Concat([]ast.Expr{selector.Object}, n.Arguments)
	parameters := slices.Concat([]*types.Type{types.AnyType}, t.BuiltinMember(name).Parameters)
	return in.fixedCall(n, method, arguments, parameters, 0)
}

// fixedCall translates a call to a function with the given arguments. It returns
// nil if the function is nil, or if the arguments are not as many as the
// parameters, because a single call can give several of them. The number of the
// first argument is used in error messages.
func (in *Interpreter) fixedCall(n *ast.Call, function fixedFunction, arguments []ast.Expr, parameters []*types.Type, number int) evaluator {
	if function == nil || len(arguments) != len(parameters) {
		return nil
	}
	pos := n.Pos()
	var values [3]evaluator
	var verify [3]func(f *frame, value Value) Value
	for i, argument := range arguments {
		values[i] = in.translateValue(argument, pos)
		t, where := parameters[i], fmt.Sprintf("argument %d of %s", number+i, functionName(n.Function))
		verify[i] = func(f *frame, value Value) Value { return store(pos, value, f.actual(t), where) }
	}

	// All the arguments are evaluated before verifying the first.
	first, second, third := values[0], values[1], values[2]
	switch len(arguments) {
	case 0:
		return func(f *frame) Value { return function(pos, nilValue, nilValue, nilValue) }
	case 1:
		return func(f *frame) Value {
			return function(pos, verify[0](f, first(f)), nilValue, nilValue)
		}
	case 2:
		return func(f *frame) Value {
			a, b := first(f), second(f)
			return function(pos, verify[0](f, a), verify[1](f, b), nilValue)
		}
	}
	return func(f *frame) Value {
		a, b, c := first(f), second(f), third(f)
		return function(pos, verify[0](f, a), verify[1](f, b), verify[2](f, c))
	}
}

// functionName returns the name of the function of a call, which is x.name or
// name.
func functionName(function ast.Expr) string {
	if selector, ok := function.(*ast.Selector); ok {
		return selector.Name
	}
	return function.(*ast.Ident).Name
}

// directPush translates the statement x.push(values), if x is certainly an array.
// This avoids the creation of a function for the method at each execution, and
// that of a slice if there is only one value. In the other cases, it returns nil.
func (in *Interpreter) directPush(n *ast.Call) executor {
	method, ok := n.Function.(*ast.Selector)
	if !ok || method.Name != "push" || n.Spread {
		return nil
	}
	t := method.ObjectType
	if t == nil || t.Kind != types.Array || t.Member("push") != nil { // a declared type can have its own
		return nil
	}
	pos, object, count := n.Pos(), in.translate(method.Object), len(n.Arguments)

	if count == 1 {
		// A call is excluded because it can return several values, which are all
		// added.
		if call, isCall := n.Arguments[0].(*ast.Call); !isCall || call.Static != nil {
			value := in.translate(n.Arguments[0])
			return func(f *frame) outcome {
				x := object(f)
				v := store(pos, value(f), x.typ.Element, "argument 1 of push")
				array := x.asArray()
				array.elements = append(array.elements, v)
				return outcome{}
			}
		}
	}

	arguments := in.translateArguments(n.Arguments)
	return func(f *frame) outcome {
		x := object(f)
		values := arguments(f, make([]Value, 0, count))
		checkArguments(pos, &Function{name: "push", typ: x.typ.BuiltinMember("push")}, values)
		array := x.asArray()
		array.elements = append(array.elements, values...)
		return outcome{}
	}
}
