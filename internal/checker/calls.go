package checker

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// results describes the values returned by a call.
type results struct {
	types []*types.Type
	// unknown is true if the function is dynamic, so that even the number of
	// values is only known at run time.
	unknown bool
}

func oneResult(t *types.Type) results {
	return results{types: []*types.Type{t}}
}

var unknownResults = results{types: []*types.Type{types.AnyType}, unknown: true}

// argument is a value passed to a function: an expression still to be checked
// or, if typ is not nil, a value whose type is already known.
type argument struct {
	expr ast.Expr // for its position and description
	typ  *types.Type
}

// onlyCall returns the call that is the only element of a list, if there is
// one. In "return f()" and "g(f())", all the results of f are passed on.
func onlyCall(list []ast.Expr) (call *ast.Call, ok bool) {
	if len(list) != 1 {
		return nil, false
	}
	call, ok = list[0].(*ast.Call)
	return call, ok
}

// singleResult returns the type of a call used as a value.
func (c *Checker) singleResult(n *ast.Call, wanted *types.Type, s *scope) *types.Type {
	r := c.callFor(n, wanted, s)
	switch len(r.types) {
	case 1:
		return r.types[0]
	case 0:
		c.fail(n.Pos(), "the function does not return a value")
	default:
		c.fail(n.Pos(), "the function returns %d values, but 1 expected", len(r.types))
	}
	return types.AnyType
}

func (c *Checker) call(n *ast.Call, s *scope) results {
	return c.callFor(n, nil, s)
}

// callFor checks a call. The type required by the context, if not nil, is only
// useful for clone, whose result has the type of its argument.
func (c *Checker) callFor(n *ast.Call, wanted *types.Type, s *scope) results {
	mistakes := len(c.errors)
	if t, isType := c.typeName(n.Function, s); isType {
		n.Static = t
		if len(c.errors) > mistakes { // the type is wrong: one error is enough
			c.arguments(n, nil, s)
			return oneResult(t)
		}
		if t.Kind == types.Channel || t.Kind == types.Mutex {
			c.creation(n, t, s)
			return oneResult(t)
		}
		return oneResult(c.conversion(n, t, s))
	}

	selector, isSelector := n.Function.(*ast.Selector)
	if isSelector {
		if sym := c.moduleMember(selector, s); sym != nil {
			return c.callSymbol(n, selector.Name, sym, nil, wanted, s)
		}
		if t, _ := c.typeName(selector.Object, s); t == nil {
			return c.callMember(n, selector, s)
		}
	}
	if name, isName := n.Function.(*ast.Ident); isName {
		if sym := s.lookup(name.Name); sym != nil && sym.kind == constantSymbol {
			return c.callSymbol(n, name.Name, sym, nil, wanted, s)
		}
	}
	return c.callType(n, "", c.expression(n.Function, s), nil, s)
}

// callSymbol checks a call to the function denoted by a name. The receiver is not nil
// if the call has the form receiver.name(...).
func (c *Checker) callSymbol(n *ast.Call, name string, sym *symbol, receiver *argument, wanted *types.Type, s *scope) results {
	if sym.builtin != "" {
		return oneResult(c.callBuiltin(n, sym.builtin, receiver, wanted, s))
	}
	if sym.kind == variableSymbol { // whose name is not the one of the function
		return c.callType(n, "", c.useVariable(n.Function.Pos(), sym, name), receiver, s)
	}
	return c.callType(n, name, c.value(n.Function.Pos(), name, sym), receiver, s)
}

// callMember checks a call x.name(...), where x is a value.
func (c *Checker) callMember(n *ast.Call, selector *ast.Selector, s *scope) results {
	object := c.expression(selector.Object, s)
	selector.Uniform = false
	if t := member(object, selector.Name); t != nil {
		c.present(selector.Object, object, s)
		if base(object).Kind == types.Task && selector.Name == "wait" && len(n.Arguments) > 1 {
			c.fail(n.Pos(), "wait expects at most 1 arguments, not %d", len(n.Arguments))
		}
		return c.callType(n, memberName(object, selector.Name), t, nil, s)
	}
	// Uniform function call syntax: x.f(...) is f(x, ...).
	sym := s.lookup(selector.Name)
	if sym != nil && object.Kind != types.Nil &&
		(sym.kind == constantSymbol || sym.kind == variableSymbol) &&
		(base(sym.typ).Kind == types.Function || sym.typ.Kind == types.Any) {
		selector.Uniform = true
		return c.callSymbol(n, selector.Name, sym, &argument{selector.Object, object}, nil, s)
	}
	c.noMember(selector, object)
	return c.callType(n, "", types.AnyType, nil, s)
}

// callType checks a call to a function of type t. The name, if known, is used
// in error messages.
func (c *Checker) callType(n *ast.Call, name string, t *types.Type, receiver *argument, s *scope) results {
	t = c.present(n.Function, t, s)
	if t.Kind != types.Function {
		if t.Kind != types.Any {
			c.fail(n.Pos(), "cannot call %v", t)
		}
		c.arguments(n, receiver, s)
		return unknownResults
	}
	c.checkArguments(n, name, t, receiver, s)
	return results{types: t.Results}
}

// checkArguments compares the arguments of a call with the parameters of the
// function.
func (c *Checker) checkArguments(n *ast.Call, name string, t *types.Type, receiver *argument, s *scope) {
	if name == "" {
		name = "the function"
	}
	var arguments []argument
	if receiver != nil {
		arguments = append(arguments, *receiver)
	}
	if call, ok := onlyCall(n.Arguments); ok && !n.Spread {
		// All the results of the call are passed to the function.
		r := c.call(call, s)
		if r.unknown {
			return
		}
		if len(r.types) == 0 {
			c.fail(call.Pos(), "the function does not return a value")
			return
		}
		for _, result := range r.types {
			arguments = append(arguments, argument{call, result})
		}
	} else {
		for _, expr := range n.Arguments {
			arguments = append(arguments, argument{expr: expr})
		}
	}

	required, valid := len(t.Parameters), true
	switch {
	case n.Spread && (!t.Variadic || len(arguments) != required):
		c.fail(n.Pos(), "... can only be used for the variadic parameter of a function")
		valid = false
	case n.Spread:
	case t.Variadic && len(arguments) < required-1:
		c.fail(n.Pos(), "%s expects at least %d arguments, not %d", name, required-1, len(arguments))
		valid = false
	case !t.Variadic && len(arguments) != required:
		c.fail(n.Pos(), "%s expects %d arguments, not %d", name, required, len(arguments))
		valid = false
	}

	for i, a := range arguments {
		switch {
		case !valid:
			if a.typ == nil {
				c.expression(a.expr, s)
			}
		case n.Spread && i == len(arguments)-1:
			c.spread(a.expr, t.Parameters[i], s)
		default:
			// The extra arguments of a variadic function belong to the last
			// parameter.
			c.argument(a, t.Parameters[min(i, required-1)], s)
		}
	}
}

func (c *Checker) argument(a argument, wanted *types.Type, s *scope) {
	if a.typ == nil {
		c.expect(a.expr, wanted, s)
	} else if !types.Assignable(a.typ, wanted) && c.numericLiteral(a.expr, base(wanted)) == nil {
		c.mismatch(a.expr.Pos(), describe(a.expr, a.typ), a.typ, wanted)
	}
}

// spread checks an argument followed by "...", whose elements are passed to a
// variadic parameter of the given type. It returns the type of the elements.
func (c *Checker) spread(expr ast.Expr, parameter *types.Type, s *scope) *types.Type {
	t := c.present(expr, c.expressionFor(expr, types.ArrayOf(parameter), s), s)
	switch {
	case t.Kind == types.Any:
		return types.AnyType
	case t.Kind != types.Array:
		c.fail(expr.Pos(), "the argument followed by ... must be an array, not %v", t)
		return types.AnyType
	case !types.Assignable(t.Element, parameter):
		c.mismatch(expr.Pos(), describe(expr, t), t, types.ArrayOf(parameter))
	}
	return t.Element
}

// arguments returns the types of the arguments of a call, when there are no
// parameters to compare them with.
func (c *Checker) arguments(n *ast.Call, receiver *argument, s *scope) []*types.Type {
	var list []*types.Type
	if receiver != nil {
		list = append(list, receiver.typ)
	}
	if call, ok := onlyCall(n.Arguments); ok && !n.Spread {
		r := c.call(call, s)
		if len(r.types) == 0 {
			c.fail(call.Pos(), "the function does not return a value")
		}
		return append(list, r.types...)
	}
	for i, expr := range n.Arguments {
		if n.Spread && i == len(n.Arguments)-1 {
			list = append(list, c.spread(expr, types.AnyType, s))
		} else {
			list = append(list, c.expression(expr, s))
		}
	}
	return list
}

// delayedCall checks the call that follows defer or spawn.
func (c *Checker) delayedCall(pos token.Position, keyword string, n *ast.Call, s *scope) results {
	r := c.call(n, s)
	if n.Static != nil {
		c.fail(pos, "%s requires a function call, not a conversion", keyword)
		return unknownResults
	}
	return r
}

// spawn returns the type of a task.
func (c *Checker) spawn(n *ast.Spawn, s *scope) *types.Type {
	r := c.delayedCall(n.Pos(), "spawn", n.Call, s)
	if r.unknown {
		return types.AnyType
	}
	var list []*types.Type
	for _, t := range r.types {
		if t.Kind == types.Nil { // such as clone(nil)
			t = types.AnyType
		}
		list = append(list, t)
	}
	n.Static = types.TaskOf(list...)
	return n.Static
}

// creation checks a call T(...) that creates a channel or a mutex. Only channels
// can have an argument, their capacity.
func (c *Checker) creation(n *ast.Call, t *types.Type, s *scope) {
	switch {
	case t.Kind == types.Mutex && len(n.Arguments) > 0:
		c.fail(n.Pos(), "a mutex is created without giving any value")
		c.arguments(n, nil, s)
	case n.Spread || len(n.Arguments) > 1:
		c.fail(n.Pos(), "a channel is created with at most one value, its capacity")
		c.arguments(n, nil, s)
	case len(n.Arguments) == 1:
		c.expect(n.Arguments[0], types.IntType, s)
	}
}

// conversion checks a call T(x).
func (c *Checker) conversion(n *ast.Call, t *types.Type, s *scope) *types.Type {
	if n.Spread || len(n.Arguments) != 1 {
		c.fail(n.Pos(), "a conversion to %v requires one value", t)
		c.arguments(n, nil, s)
		return t
	}
	// Only the literals that could not have another type take it from the
	// conversion: []int([1.5]) and byte(300) convert the elements and the value.
	value := n.Arguments[0]
	var wanted *types.Type
	if base(t).Kind == types.Union { // it is the same as an assignment
		wanted = t
	}
	switch value.(type) {
	case *ast.MapLit:
		if base(t).Kind == types.Map {
			wanted = t
		}
	case *ast.FunctionLit:
		wanted = t
	}
	from := c.expressionFor(value, wanted, s)
	if t.Kind != types.Optional && t.Kind != types.Any {
		from = c.present(value, from, s)
	}
	switch {
	case types.Convertible(base(from), t):
	case t.Kind == types.String:
		c.fail(n.Pos(), "cannot convert %s to %v: use tostring", describe(value, from), t)
	default:
		c.fail(n.Pos(), "cannot convert %s to %v", describe(value, from), t)
	}
	return t
}

// callBuiltin checks a call to a predeclared function whose result has the type
// of its arguments, which cannot be described by a function type.
func (c *Checker) callBuiltin(n *ast.Call, name string, receiver *argument, wanted *types.Type, s *scope) *types.Type {
	if name == "clone" {
		if receiver == nil && len(n.Arguments) == 1 && !n.Spread {
			return c.expressionFor(n.Arguments[0], wanted, s)
		}
		list := c.arguments(n, receiver, s)
		if len(list) != 1 || n.Spread {
			c.fail(n.Pos(), "clone expects 1 arguments, not %d", len(list))
			return types.AnyType
		}
		return list[0]
	}

	// min and max
	list := c.arguments(n, receiver, s)
	if len(list) == 0 || n.Spread && len(list) < 2 {
		c.fail(n.Pos(), "%s expects at least 1 arguments, not 0", name)
		return types.AnyType
	}
	result := list[0]
	operator := token.Less
	if name == "max" {
		operator = token.Greater
	}
	if !c.ordered(n.Pos(), operator, result, result) {
		return types.AnyType
	}
	for _, t := range list[1:] {
		if !c.ordered(n.Pos(), operator, t, result) {
			return types.AnyType
		}
		switch common := types.Common(result, t); {
		case common != nil:
			result = common
		case t.Kind == types.Any:
			result = types.AnyType
		}
	}
	return result
}

// typeName returns the type denoted by an expression, if it does denote one, as
// in the conversion T(x).
func (c *Checker) typeName(expr ast.Expr, s *scope) (t *types.Type, isType bool) {
	switch n := expr.(type) {
	case *ast.TypeExpr:
		return c.resolve(n.Type, s), true
	case *ast.Ident:
		if sym := s.lookup(n.Name); sym != nil && sym.kind == typeSymbol {
			return c.typeOf(n.Pos(), n.Name, sym, s), true
		}
	case *ast.Index: // a generic type with an argument, such as channel[int]
		name, ok := n.Object.(*ast.Ident)
		if !ok || !c.isGeneric(s.lookup(name.Name)) {
			return nil, false
		}
		argument, isType := c.typeArgument(n.Key, s)
		if !isType {
			c.fail(n.Key.Pos(), "expected a type between the brackets of %s", name.Name)
			argument = types.AnyType
		}
		return c.instantiate(name.Pos(), s.lookup(name.Name), []*types.Type{argument}), true
	case *ast.Selector:
		module, ok := n.Object.(*ast.Ident)
		if !ok {
			return nil, false
		}
		if sym := s.lookup(module.Name); sym != nil && sym.kind == moduleSymbol {
			if exported := sym.module.exports[n.Name]; exported != nil && exported.kind == typeSymbol {
				return exported.typ, true
			}
		}
	}
	return nil, false
}

// typeArgument is like typeName, for the expression in brackets in
// channel[int](), which can also be a union: the parser cannot distinguish it
// from the operator in a[x | y].
func (c *Checker) typeArgument(expr ast.Expr, s *scope) (t *types.Type, isType bool) {
	n, ok := expr.(*ast.Binary)
	if !ok || n.Operator != token.Pipe {
		return c.typeName(expr, s)
	}
	left, isType := c.typeArgument(n.Left, s)
	if !isType {
		return nil, false
	}
	right, isType := c.typeArgument(n.Right, s)
	if !isType {
		return nil, false
	}
	c.unionMember(n.Left.Pos(), left)
	c.unionMember(n.Right.Pos(), right)
	return types.UnionOf(left, right), true
}

// moduleMember returns the symbol denoted by module.name. It is nil if what
// precedes the dot is not a module.
func (c *Checker) moduleMember(n *ast.Selector, s *scope) *symbol {
	name, ok := n.Object.(*ast.Ident)
	if !ok {
		return nil
	}
	imported := s.lookup(name.Name)
	if imported == nil || imported.kind != moduleSymbol {
		return nil
	}
	if sym := c.findExported(n.Pos(), imported, n.Name); sym != nil {
		return sym
	}
	return &symbol{kind: constantSymbol, typ: types.AnyType}
}

// selector returns the type of x.name, when it is not the function of a call.
func (c *Checker) selector(n *ast.Selector, s *scope) *types.Type {
	if sym := c.moduleMember(n, s); sym != nil {
		return c.value(n.Pos(), n.Name, sym)
	}
	if t, isType := c.typeName(n.Object, s); isType {
		return c.enumerator(n, t)
	}
	object := c.expression(n.Object, s)
	if t := member(object, n.Name); t != nil {
		c.present(n.Object, object, s)
		return t
	}
	c.noMember(n, object)
	return types.AnyType
}

// enumerator returns the type of T.name.
func (c *Checker) enumerator(n *ast.Selector, t *types.Type) *types.Type {
	switch {
	case t.Kind == types.Any:
		return t // probably because of another mistake
	case t.Kind != types.Enum:
		c.fail(n.Pos(), "%v is a type, not a value", t)
		return types.AnyType
	case t.Enumerator(n.Name) == nil:
		c.fail(n.Pos(), "%v has no enumerator %s", t, n.Name)
	}
	n.Static = t
	return t
}

// member returns the type of the member of a value of type t, or nil if there
// is none (SPEC.md, "Selectors").
func member(t *types.Type, name string) *types.Type {
	t = base(t)
	if t.Kind == types.Any {
		return t
	}
	if t.Kind == types.Union {
		common := member(t.Members[0], name)
		for _, m := range t.Members[1:] {
			if other := member(m, name); common == nil || other == nil || !types.Identical(common, other) {
				return nil
			}
		}
		return common
	}
	if m := t.Member(name); m != nil {
		return m.Type
	}
	if builtin := t.BuiltinMember(name); builtin != nil {
		return builtin
	}
	if t.IsObject() {
		return types.AnyType
	}
	return nil
}

// memberName returns the name of a method for error messages.
func memberName(object *types.Type, name string) string {
	object = base(object)
	m := object.Member(name)
	switch {
	case object.Kind == types.Union:
		return name
	case m == nil:
		return name // a built-in method
	case m.IsField:
		return ""
	}
	return object.String() + "." + name
}

// noMember reports that a value of type t has no member with the name of the
// selector.
func (c *Checker) noMember(n *ast.Selector, t *types.Type) {
	t = base(t)
	switch t.Kind {
	case types.Nil:
		c.fail(n.Pos(), "cannot access %s: the value is nil", n.Name)
	case types.Union:
		first := t.Members[0]
		for _, m := range t.Members {
			if member(m, n.Name) == nil {
				c.fail(n.Pos(), "%v has no member %s: it is missing in %v", t, n.Name, m)
				return
			}
		}
		for _, m := range t.Members {
			if x, y := member(first, n.Name), member(m, n.Name); !types.Identical(x, y) {
				c.fail(n.Pos(), "%v has no member %s: it is %v in %v, but %v in %v", t, n.Name, x, first, y, m)
				return
			}
		}
	case types.Map:
		c.fail(n.Pos(), "%v has no member %s: use [%q] for the entry", t, n.Name, n.Name)
	default:
		c.fail(n.Pos(), "%v has no member %s", t, n.Name)
	}
}
