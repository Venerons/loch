package interp

import (
	"strings"
	"unicode/utf8"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// evaluator computes the value of an expression, during the call to which the
// frame belongs.
//
// Each expression is translated only once into its evaluator, which is a Go
// closure: it contains the evaluators of its operands, and all that can be found
// out in advance, such as where a variable is. Executing it is much faster than
// examining the syntax tree again each time.
type evaluator func(f *frame) Value

// listEvaluator computes the values of a list of expressions.
type listEvaluator func(f *frame) []Value

// translate returns the evaluator of an expression, or nil if the expression is
// missing.
func (in *Interpreter) translate(expr ast.Expr) evaluator {
	switch n := expr.(type) {
	case nil:
		return nil
	case *ast.Ident:
		return in.translateName(n)
	case *ast.IntLit:
		return translateNumber(intValue(n.Value), n.Static)
	case *ast.FloatLit:
		return translateNumber(floatValue(n.Value), n.Static)
	case *ast.StringLit:
		return constant(stringValue(n.Value))
	case *ast.Interpolation:
		return in.translateInterpolation(n)
	case *ast.ArrayLit:
		return in.translateArray(n)
	case *ast.MapLit:
		return in.translateMap(n)
	case *ast.FunctionLit:
		return func(f *frame) Value { return functionValue(in.newFunction("", n, f)) }
	case *ast.StructLit:
		return in.translateStruct(n)
	case *ast.TypeAssertion:
		pos, object, static := n.Pos(), in.translate(n.Object), n.Static
		return func(f *frame) Value {
			value, t := object(f), f.actual(static)
			if !hasType(value, t) {
				throw(pos, types.TypeError, "the value is %s, not %v", value.typeName(), t)
			}
			return value
		}
	case *ast.TypeTest:
		return conditionValue(in.directCondition(n))
	case *ast.Unary:
		if condition := in.directCondition(n); condition != nil {
			return conditionValue(condition)
		}
		pos, operator, operand := n.Pos(), n.Operator, in.translate(n.Operand)
		return func(f *frame) Value { return in.unaryOperation(pos, operator, operand(f)) }
	case *ast.Binary:
		return in.translateBinary(n)
	case *ast.IfExpr:
		return in.translateIfExpr(n)
	case *ast.Selector:
		return in.translateSelector(n)
	case *ast.OptionalChain:
		object, rest := in.translateObject(n), in.translate(n.Rest)
		return func(f *frame) Value {
			if !object(f) {
				return nilValue
			}
			return rest(f)
		}
	case *ast.Present:
		index := n.Location.Index
		return func(f *frame) Value { return f.locals[index] }
	case *ast.Index:
		return in.translateIndex(n)
	case *ast.Slice:
		pos, object := n.Pos(), in.translate(n.Object)
		low, high := in.translate(n.Low), in.translate(n.High)
		return func(f *frame) Value {
			x := object(f)
			from := low.optional(f)
			return getSlice(pos, x, from, high.optional(f))
		}
	case *ast.Spawn:
		return in.translateSpawn(n, false)
	default:
		call := expr.(*ast.Call) // the only kind of expression left
		return in.translateSingle(call, call.Pos())
	}
}

// constant returns the evaluator of an expression whose value is always the same.
func constant(value Value) evaluator {
	return func(*frame) Value { return value }
}

// optional evaluates an expression that may be missing.
func (e evaluator) optional(f *frame) *Value {
	if e == nil {
		return nil
	}
	value := e(f)
	return &value
}

func (in *Interpreter) translateName(n *ast.Ident) evaluator {
	pos, name, location := n.Pos(), n.Name, n.Location
	if location == nil {
		return func(*frame) Value { failUndeclared(pos, name); return nilValue }
	}
	index := location.Index
	switch location.Kind {
	case ast.Local:
		return func(f *frame) Value { return f.locals[index] }
	case ast.Cell:
		return func(f *frame) Value { return *f.cells[index] }
	case ast.Captured:
		return func(f *frame) Value { return *f.function.captured[index] }
	case ast.Predeclared:
		return constant(in.predeclared.variables[index].value)
	}
	return func(f *frame) Value {
		v := f.function.module.variables[index]
		if v == nil {
			failUndeclared(pos, name)
		}
		return v.value
	}
}

// failUndeclared reports the use of a variable of the module by a function that
// has been called too early. The checker has verified that the declaration
// exists.
func failUndeclared(pos token.Position, name string) {
	fail(pos, "%s is used before its declaration is executed", name)
}

// translateNumber returns the evaluator of a numeric literal of the given type.
func translateNumber(v Value, t *types.Type) evaluator {
	convert := func(t *types.Type) Value {
		if t.IsNumeric() {
			return convertNumber(v, t)
		}
		return v // a type parameter that stands for any
	}
	if t.Kind == types.Parameter {
		return func(f *frame) Value { return convert(f.actual(t)) }
	}
	return constant(convert(t))
}

func (in *Interpreter) translateInterpolation(n *ast.Interpolation) evaluator {
	texts, positions, values := n.Texts, positionsOf(n.Values), in.translateEach(n.Values)
	return func(f *frame) Value {
		var text strings.Builder
		for i, value := range values {
			text.WriteString(texts[i])
			text.WriteString(in.toString(positions[i], value(f)))
		}
		text.WriteString(texts[len(texts)-1])
		return stringValue(text.String())
	}
}

func (in *Interpreter) translateArray(n *ast.ArrayLit) evaluator {
	static, positions, values := n.Static, positionsOf(n.Elements), in.translateEach(n.Elements)
	return func(f *frame) Value {
		t := f.actual(static)
		elements := make([]Value, len(values))
		for i, value := range values {
			elements[i] = store(positions[i], value(f), t.Element, "the array")
		}
		return arrayValue(t, elements)
	}
}

func (in *Interpreter) translateMap(n *ast.MapLit) evaluator {
	type entry struct {
		pos        token.Position
		key, value evaluator
	}
	static, entries := n.Static, make([]entry, len(n.Entries))
	for i, e := range n.Entries {
		entries[i] = entry{e.Key.Pos(), in.translate(e.Key), in.translate(e.Value)}
	}
	return func(f *frame) Value {
		m := mapValue(f.actual(static), newMap())
		for _, e := range entries {
			key := e.key(f)
			in.setIndex(e.pos, m, key, e.value(f))
		}
		return m
	}
}

func (in *Interpreter) translateStruct(n *ast.StructLit) evaluator {
	type field struct {
		pos   token.Position
		index int
		value evaluator
		where string
	}
	static, given := n.Static, make([]field, len(n.Fields))
	for i, f := range n.Fields {
		given[i] = field{f.Pos(), fieldIndex(static, f.Name), in.translate(f.Value), "field " + f.Name}
	}
	return func(f *frame) Value {
		t := f.actual(static)
		fields := make([]Value, len(t.Fields)) // the fields that are not given are nil
		for i := range given {
			g := &given[i]
			fields[g.index] = store(g.pos, g.value(f), t.Fields[g.index].Type, g.where)
		}
		return structValue(t, fields)
	}
}

func (in *Interpreter) translateBinary(n *ast.Binary) evaluator {
	if operation := in.translateDirect(n); operation != nil {
		return operation
	}
	pos, operator := n.Pos(), n.Operator
	left, right := in.translate(n.Left), in.translate(n.Right)

	// logical evaluates an operand of && or ||.
	logical := func(operand evaluator, f *frame) bool {
		value := operand(f)
		if value.kind() != types.Bool {
			throw(pos, types.TypeError, "the operands of %v must be bool, not %s", operator, value.typeName())
		}
		return value.asBool()
	}
	// These operators evaluate the right operand only if needed.
	switch operator {
	case token.AndAnd:
		return func(f *frame) Value { return boolValue(logical(left, f) && logical(right, f)) }
	case token.OrOr:
		return func(f *frame) Value { return boolValue(logical(left, f) || logical(right, f)) }
	case token.Coalesce:
		rightPos, static := n.Right.Pos(), n.Static
		return func(f *frame) Value {
			if value := left(f); !value.isNil() {
				return value
			}
			return store(rightPos, right(f), f.actual(static), "the result of ??")
		}
	}
	return func(f *frame) Value {
		x := left(f)
		return in.binaryOperation(pos, operator, x, right(f))
	}
}

func (in *Interpreter) translateIfExpr(n *ast.IfExpr) evaluator {
	// The branches can have different types, such as int and float.
	branch := func(expr ast.Expr) evaluator {
		pos, value, static := expr.Pos(), in.translate(expr), n.Static
		return func(f *frame) Value {
			return store(pos, value(f), f.actual(static), "the result of the if expression")
		}
	}
	init := in.translateInit(n.Init)
	condition, then, otherwise := in.translateCondition(n.Condition), branch(n.Then), branch(n.Else)
	return func(f *frame) Value {
		init(f)
		if condition(f) {
			return then(f)
		}
		return otherwise(f)
	}
}

// translateCondition translates an expression that must be a bool.
func (in *Interpreter) translateCondition(expr ast.Expr) func(f *frame) bool {
	if condition := in.directCondition(expr); condition != nil {
		return condition
	}
	pos, condition := expr.Pos(), in.translate(expr)
	return func(f *frame) bool {
		value := condition(f)
		if value.kind() != types.Bool {
			throw(pos, types.TypeError, "a condition must be a bool, not %s", value.typeName())
		}
		return value.asBool()
	}
}

func (in *Interpreter) translateSelector(n *ast.Selector) evaluator {
	if n.Static != nil {
		return constant(numberValue(n.Static, n.Static.Enumerator(n.Name).Value))
	}
	pos, name, object := n.Pos(), n.Name, in.translate(n.Object)
	if member := directMember(n); member != nil {
		return func(f *frame) Value { return member(object(f)) }
	}
	if !mayBeModule(n.Object) {
		return func(f *frame) Value { return in.member(pos, object(f), name) }
	}
	return func(f *frame) Value {
		if v := moduleMember(n, f); v != nil {
			return v.value
		}
		return in.member(pos, object(f), name)
	}
}

// mayBeModule reports whether an expression can be the name of a module.
func mayBeModule(expr ast.Expr) bool {
	name, ok := expr.(*ast.Ident)
	return ok && name.Location != nil && name.Location.Kind == ast.Global
}

// moduleMember returns the variable that a selector refers to if it has the form
// module.name, and nil otherwise. The object must be a global name.
func moduleMember(n *ast.Selector, f *frame) *variable {
	v := f.function.module.variables[n.Object.(*ast.Ident).Location.Index]
	if v != nil && v.module != nil {
		return v.module.exports[n.Name]
	}
	return nil
}

// translateObject returns a function that evaluates the object of a chain
// object?.rest, and puts it where the rest expects it. If the object is nil, the
// function returns false: the rest must not be evaluated.
func (in *Interpreter) translateObject(n *ast.OptionalChain) func(f *frame) bool {
	object, index := in.translate(n.Object), n.Present.Location.Index
	return func(f *frame) bool {
		value := object(f)
		f.locals[index] = value
		return !value.isNil()
	}
}

func (in *Interpreter) translateIndex(n *ast.Index) evaluator {
	pos, object := n.Pos(), in.translate(n.Object)
	if instance := n.Instance; instance != nil {
		return func(f *frame) Value {
			value := object(f)
			if value.kind() != types.Function || value.asFunction().generic == nil {
				// The interactive session has declared the name again.
				throw(pos, types.TypeError, "%s does not accept type arguments", value.typeName())
			}
			return functionValue(in.instantiate(pos, value.asFunction(), instance, true, f))
		}
	}
	if index := in.directIndex(n); index != nil {
		return func(f *frame) Value {
			array := object(f).asArray()
			i := index(f)
			return array.elements[checkRange(pos, i, len(array.elements))]
		}
	}
	key := in.translate(n.Key)
	if n.ObjectType != nil && n.ObjectType.Kind == types.Array {
		return func(f *frame) Value {
			array := object(f).asArray()
			i := key(f)
			return array.elements[checkIndex(pos, i, len(array.elements))]
		}
	}
	return func(f *frame) Value {
		x := object(f)
		return in.getIndex(pos, x, key(f))
	}
}

func (in *Interpreter) translateSpawn(n *ast.Spawn, detached bool) evaluator {
	pos, call, static := n.Call.Pos(), in.translateCall(n.Call), n.Static
	return func(f *frame) Value { return in.spawn(pos, call(f), f.actual(static), detached) }
}

// translateValue translates an expression that must have exactly one value. The
// position is that of the errors about the number of results, if it is a call.
func (in *Interpreter) translateValue(expr ast.Expr, user token.Position) evaluator {
	if call, ok := expr.(*ast.Call); ok {
		return in.translateSingle(call, user)
	}
	return in.translate(expr)
}

// translateSingle translates a call whose only result is used as a value. The
// position is that of the errors about the number of results.
func (in *Interpreter) translateSingle(n *ast.Call, user token.Position) evaluator {
	if n.Static != nil {
		return in.translateConversion(n)
	}
	if call := in.directCall(n); call != nil {
		return call
	}
	pos, call := n.Pos(), in.translateCall(n)
	return func(f *frame) Value { return in.result(pos, call(f), user) }
}

// translateConversion translates T(...), which is a conversion or creates a
// channel or a mutex.
func (in *Interpreter) translateConversion(n *ast.Call) evaluator {
	pos, static := n.Pos(), n.Static
	var argument evaluator
	if len(n.Arguments) > 0 {
		argument = in.translate(n.Arguments[0])
	}
	return func(f *frame) Value {
		t := f.actual(static)
		switch t.Kind {
		case types.Channel:
			return newChannel(pos, t, argument.optional(f))
		case types.Mutex:
			return Value{typ: t, ref: &Mutex{}}
		}
		return convert(pos, argument(f), t)
	}
}

func (in *Interpreter) translateEach(list []ast.Expr) []evaluator {
	evaluators := make([]evaluator, len(list))
	for i, expr := range list {
		evaluators[i] = in.translate(expr)
	}
	return evaluators
}

func positionsOf(list []ast.Expr) []token.Position {
	positions := make([]token.Position, len(list))
	for i, expr := range list {
		positions[i] = expr.Pos()
	}
	return positions
}

// translateArguments translates a list of expressions. The function it returns
// appends their values to another list. If the expressions are a single call,
// its results are all appended: this is how "return f()" and "g(f())" pass them
// on.
func (in *Interpreter) translateArguments(list []ast.Expr) func(f *frame, values []Value) []Value {
	if len(list) == 1 {
		if n, ok := list[0].(*ast.Call); ok && n.Static == nil {
			if call := in.directCall(n); call != nil {
				return func(f *frame, values []Value) []Value { return append(values, call(f)) }
			}
			pos, call := n.Pos(), in.translateCall(n)
			return func(f *frame, values []Value) []Value {
				c := call(f)
				if c.frame != nil && len(c.function.typ.Results) == 1 {
					return append(values, in.result(pos, c, pos))
				}
				results := in.results(pos, c)
				checkResults(pos, results)
				return append(values, results...)
			}
		}
	}
	evaluators := in.translateEach(list)
	return func(f *frame, values []Value) []Value {
		for _, evaluate := range evaluators {
			values = append(values, evaluate(f))
		}
		return values
	}
}

// translateExactly translates a list of expressions that must give a certain
// number of values. The position is that of the errors about their number.
func (in *Interpreter) translateExactly(count int, pos token.Position, list []ast.Expr) listEvaluator {
	if len(list) == 1 && count == 2 {
		// The form "value, ok = x.(T)" does not throw.
		if n, isAssertion := list[0].(*ast.TypeAssertion); isAssertion {
			object, static := in.translate(n.Object), n.Static
			return func(f *frame) []Value {
				value := object(f)
				if !hasType(value, f.actual(static)) {
					return []Value{nilValue, boolValue(false)}
				}
				return []Value{value, boolValue(true)}
			}
		}
	}
	values := in.translateArguments(list)
	return func(f *frame) []Value {
		result := values(f, make([]Value, 0, count))
		checkCount(pos, result, count)
		return result
	}
}

// translateAll translates an expression used as a statement. The functions that
// it calls can return any number of values.
func (in *Interpreter) translateAll(expr ast.Expr) listEvaluator {
	switch n := expr.(type) {
	case *ast.Spawn:
		spawn := in.translateSpawn(n, true)
		return func(f *frame) []Value { spawn(f); return nil }
	case *ast.Call:
		if n.Static == nil {
			pos, call := n.Pos(), in.translateCall(n)
			return func(f *frame) []Value { return in.results(pos, call(f)) }
		}
	case *ast.OptionalChain:
		object, rest := in.translateObject(n), in.translateAll(n.Rest)
		return func(f *frame) []Value {
			if !object(f) {
				return []Value{nilValue}
			}
			return rest(f)
		}
	}
	value := in.translate(expr)
	return func(f *frame) []Value { return []Value{value(f)} }
}

// translateExpression translates an expression used as a statement, whose values
// are ignored.
func (in *Interpreter) translateExpression(expr ast.Expr) executor {
	if n, ok := expr.(*ast.Call); ok && n.Static == nil {
		if push := in.directPush(n); push != nil {
			return push
		}
		if call := in.directCall(n); call != nil {
			return func(f *frame) outcome { call(f); return outcome{} }
		}
		pos, call := n.Pos(), in.translateCall(n)
		return func(f *frame) outcome { in.execute(pos, call(f)); return outcome{} }
	}
	values := in.translateAll(expr)
	return func(f *frame) outcome { values(f); return outcome{} }
}

// translateRange returns a function that computes the first and last integer of
// a range. If the range is empty, high is less than low.
func (in *Interpreter) translateRange(n *ast.Range) func(f *frame) (low, high int64) {
	pos, halfOpen, start, end := n.Pos(), n.HalfOpen, in.translate(n.Low), in.translate(n.High)
	return func(f *frame) (low, high int64) {
		low = checkInteger(pos, start(f), "the start of a range")
		high = checkInteger(pos, end(f), "the end of a range")
		if halfOpen {
			if high <= low {
				return 0, -1 // empty; high - 1 could wrap around
			}
			high--
		}
		return low, high
	}
}

// newFunction creates a function, which remembers the variables it uses among
// those of the function being executed.
func (in *Interpreter) newFunction(name string, literal *ast.FunctionLit, f *frame) *Function {
	captured := make([]*Value, len(literal.Captured))
	for i, location := range literal.Captured {
		captured[i] = in.variable(location, f)
	}
	return &Function{
		name: name, typ: f.actual(literal.Static), instance: f.function.instance,
		code: in.codeOf(literal), captured: captured, module: f.function.module,
	}
}

// firstCharacter returns the first character of a string that is not empty. A
// byte that is not valid UTF-8 counts as a character.
func firstCharacter(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
}
