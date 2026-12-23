package checker

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// typeParameters declares the type parameters of a generic, in a new scope that
// will enclose its definition. Their constraints are not examined yet, because
// they can mention types that have not been declared: see constraints.
func (c *Checker) typeParameters(list []ast.TypeParameter, s *scope) ([]*types.Type, *scope) {
	inner := newScope(s)
	var parameters []*types.Type
	for _, parameter := range list {
		t := &types.Type{Kind: types.Parameter, Name: parameter.Name, Constraint: types.AnyType}
		c.declare(parameter.Pos(), parameter.Name, &symbol{kind: typeSymbol, typ: t}, inner)
		parameters = append(parameters, t)
	}
	return parameters, inner
}

// constraints finds the constraints of the type parameters declared by
// typeParameters.
func (c *Checker) constraints(list []ast.TypeParameter, parameters []*types.Type, inner *scope) {
	for i, parameter := range list {
		parameters[i].Constraint = c.constraint(parameter.Constraint, inner)
	}
}

func (c *Checker) constraint(n ast.Type, s *scope) *types.Type {
	if named, ok := n.(*ast.NamedType); ok && named.Module == "" {
		if sym := s.lookup(named.Name); sym != nil && sym.kind == typeSymbol && isConstraint(sym.typ) {
			return sym.typ
		}
	}
	mistakes := len(c.errors)
	t := c.resolve(n, s)
	if len(c.errors) > mistakes {
		return types.AnyType
	}
	c.later(func() { // the type may still be incomplete
		switch t.Kind {
		case types.Any, types.Interface, types.Union:
		default:
			c.fail(n.Pos(), "%v cannot be a constraint: use an interface, a union, or one of any, comparable, "+
				"hashable, ordered and number", t)
		}
	})
	return t
}

// isConstraint reports whether a type is one of the predeclared constraints,
// which are not really types.
func isConstraint(t *types.Type) bool { return t != nil && t.Kind == types.Constraint }

// named returns the symbol denoted by an expression of the form "name" or
// "module.name", and its name. It is nil if the expression is something else, or
// if the name does not exist.
func (c *Checker) named(expr ast.Expr, s *scope) (*symbol, string) {
	switch n := expr.(type) {
	case *ast.Ident:
		return s.lookup(n.Name), n.Name
	case *ast.Selector:
		if module, ok := n.Object.(*ast.Ident); ok {
			if sym := s.lookup(module.Name); sym != nil && sym.kind == moduleSymbol {
				return sym.module.exports[n.Name], n.Name
			}
		}
	}
	return nil, ""
}

// isGenericType reports whether a symbol is a type that requires type arguments,
// or can have them.
func (c *Checker) isGenericType(sym *symbol) bool {
	return sym != nil && sym.kind == typeSymbol && (sym.generic != nil ||
		sym.alias != nil && len(sym.alias.TypeParameters) > 0 ||
		sym == c.universe.symbols["task"] || sym == c.universe.symbols["channel"] || sym == c.universe.symbols["iter"])
}

// instantiateType returns the type denoted by a generic type with some arguments.
func (c *Checker) instantiateType(pos token.Position, name string, sym *symbol, arguments []*types.Type, s *scope) *types.Type {
	switch sym {
	case c.universe.symbols["task"]:
		return types.TaskOf(arguments...)
	case c.universe.symbols["channel"]:
		if len(arguments) != 1 {
			c.fail(pos, "channel requires one type argument, not %d", len(arguments))
			return types.AnyType
		}
		return types.ChannelOf(arguments[0])
	case c.universe.symbols["iter"]:
		if len(arguments) > 2 {
			c.fail(pos, "iter requires one or two type arguments, not %d", len(arguments))
			return types.AnyType
		}
		return types.IteratorOf(arguments...)
	}
	c.resolveAlias(sym, s)
	if sym.generic.Type == nil {
		c.fail(pos, "the type %s is defined in terms of itself", name)
		return types.AnyType
	}
	if instance := c.instantiate(pos, name, sym.generic, arguments); instance != nil {
		return instance.Type
	}
	return types.AnyType
}

// instantiate returns the instance of a generic with the given arguments, or nil
// if there are too many or too few of them.
func (c *Checker) instantiate(pos token.Position, name string, g *types.Generic, arguments []*types.Type) *types.Instance {
	if len(arguments) != len(g.Parameters) {
		c.fail(pos, "wrong number of type arguments for %s: %d instead of %d", name, len(arguments), len(g.Parameters))
		return nil
	}
	instance := g.Instantiate(arguments)
	c.later(func() { // the types may still be incomplete
		for i, argument := range arguments {
			constraint := instance.Actual(g.Parameters[i].Constraint)
			if argument.Satisfies(constraint) {
				continue
			}
			reason := ""
			if constraint.Kind == types.Interface && argument.Kind != types.Optional {
				reason = ": " + whyNotImplemented(argument, constraint)
			}
			c.fail(pos, "%v does not satisfy %v, the constraint of %s%s", argument, constraint, g.Parameters[i].Name, reason)
		}
	})
	return instance
}

// typeArguments returns the types in the brackets of name[A, B], when it is
// parsed as an expression.
func (c *Checker) typeArguments(n *ast.Index, name string, s *scope) []*types.Type {
	var arguments []*types.Type
	for _, expr := range append([]ast.Expr{n.Key}, n.Others...) {
		argument, isType := c.typeArgument(expr, s)
		if !isType {
			c.fail(expr.Pos(), "expected a type between the brackets of %s", name)
			argument = types.AnyType
		}
		arguments = append(arguments, argument)
	}
	return arguments
}

// typeArgument is like typeName, for one of the expressions in brackets in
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

// genericFunction returns the type of name[A, B], where the name is the one of a
// generic function. Otherwise, ok is false.
func (c *Checker) genericFunction(n *ast.Index, s *scope) (t *types.Type, ok bool) {
	n.Instance = nil
	sym, name := c.named(n.Object, s)
	if sym == nil || sym.kind != constantSymbol || sym.generic == nil {
		return nil, false
	}
	n.Instance = c.instantiate(n.Pos(), name, sym.generic, c.typeArguments(n, name, s))
	if n.Instance == nil {
		return types.AnyType, true
	}
	return n.Instance.Type, true
}

// callGeneric checks a call to a generic function without type arguments, which
// are inferred from the arguments.
func (c *Checker) callGeneric(n *ast.Call, name string, g *types.Generic, receiver *argument, s *scope) results {
	arguments, known := c.collectArguments(n, receiver, s)
	if known && !c.checkCount(n, name, g.Type, arguments, s) {
		return unknownResults
	}
	inferred := newInference(g)
	if known {
		inferred.conflict = func(parameter, one, other *types.Type) {
			c.fail(n.Pos(), "the type %s could be %v or %v: write it explicitly, as in %s[...]", parameter.Name, one, other, name)
		}
		c.infer(inferred, n, arguments, s)
	}
	for _, parameter := range g.Parameters {
		if inferred.found[parameter] == nil && known && !inferred.dynamic {
			c.fail(n.Pos(), "cannot infer the type %s: write it explicitly, as in %s[...]", parameter.Name, name)
		}
	}
	n.Instance = c.instantiate(n.Pos(), name, g, inferred.arguments())
	if known {
		c.checkArguments(n, n.Instance.Type, arguments, s)
	}
	return results{types: n.Instance.Type.Results}
}

// inference is what has been found out about the type parameters of a function
// from the arguments of a call.
type inference struct {
	generic *types.Generic
	found   map[*types.Type]*types.Type // by type parameter
	// exact contains the parameters whose type cannot change, because they are
	// part of another type: if a []T is a []int, T can only be int.
	exact map[*types.Type]bool
	// dynamic is true if an argument, being dynamic, says nothing about some of
	// the parameters: if nothing else does, they are any.
	dynamic bool
	// conflict is called if two arguments require different types.
	conflict func(parameter, one, other *types.Type)
}

// newInference returns an inference that ignores the conflicts.
func newInference(g *types.Generic) *inference {
	return &inference{
		generic: g, found: make(map[*types.Type]*types.Type), exact: make(map[*types.Type]bool),
		conflict: func(parameter, one, other *types.Type) {},
	}
}

// arguments returns the type arguments found, and any for the missing ones.
func (i *inference) arguments() []*types.Type {
	var list []*types.Type
	for _, parameter := range i.generic.Parameters {
		t := i.found[parameter]
		if t == nil {
			t = types.AnyType
		}
		list = append(list, t)
	}
	return list
}

// infer finds the type arguments of a call. An expression whose type does not
// depend on the context is examined here, and its type is recorded.
//
// The literals say less than the other arguments, and are considered after them:
// in max_of(x, 1), the number takes the type of x if it can, and in
// map_all(list, fn (x) { ... }), the type of x is the one of the elements.
func (c *Checker) infer(i *inference, n *ast.Call, arguments []argument, s *scope) {
	parameters := i.generic.Type.Parameters
	required := func(index int) *types.Type {
		t := parameters[min(index, len(parameters)-1)]
		if n.Spread && index == len(arguments)-1 {
			return types.ArrayOf(t)
		}
		return t
	}

	for index := range arguments {
		a, t := &arguments[index], required(index)
		switch literal := a.expr.(type) {
		case *ast.FunctionLit:
			if t.Kind == types.Function {
				continue
			}
		case *ast.ArrayLit:
			if len(literal.Elements) == 0 {
				continue
			}
		}
		if !t.HasParameters() || a.typ == nil && isNumber(a.expr) {
			continue
		}
		found := a.typ
		if found == nil {
			found = c.expression(a.expr, s)
			if !dependsOnContext(a.expr) {
				a.typ = found
			}
		}
		i.match(t, found, false)
	}

	for index, a := range arguments {
		t := base(required(index))
		if a.typ != nil || !isNumber(a.expr) || !slices.Contains(i.generic.Parameters, t) {
			continue
		}
		if known := i.found[t]; known == nil || known.Kind != types.Any && c.numericLiteral(a.expr, base(known)) == nil {
			i.match(t, c.expression(a.expr, s), false)
		}
	}

	for index, a := range arguments {
		literal, isLiteral := a.expr.(*ast.FunctionLit)
		t := required(index)
		if !isLiteral || t.Kind != types.Function {
			continue
		}
		// What is not known yet, and the literal does not say, is any.
		expected := i.generic.Instantiate(i.arguments()).Actual(t)
		if literal.Signature.Results == nil {
			for _, parameter := range i.generic.Parameters {
				inResult := slices.ContainsFunc(t.Results, func(result *types.Type) bool {
					return slices.Contains(result.Mentioned(), parameter)
				})
				if inResult && i.found[parameter] == nil {
					c.implicitAny(literal.Pos(), "the function does not declare its result, so the type %s is any", parameter.Name)
				}
			}
		}
		i.match(t, c.signature(literal.Signature, expected, s), true)
	}
}

// isNumber reports whether an expression is a numeric literal, which can have a
// minus sign.
func isNumber(expr ast.Expr) bool {
	if n, ok := expr.(*ast.Unary); ok && n.Operator == token.Minus {
		expr = n.Operand
	}
	switch expr.(type) {
	case *ast.IntLit, *ast.FloatLit:
		return true
	}
	return false
}

// dependsOnContext reports whether an expression is a literal that can have
// different types.
func dependsOnContext(expr ast.Expr) bool {
	switch expr.(type) {
	case *ast.ArrayLit, *ast.MapLit, *ast.FunctionLit:
		return true
	}
	return isNumber(expr)
}

// match compares the type of a parameter of the function with the one of its
// argument, to find which types correspond to the type parameters. If they are
// not compatible, it is not reported here: the arguments will be checked when
// the type arguments are known. inside is true if the types are part of others,
// so that they must be identical.
func (i *inference) match(t, argument *types.Type, inside bool) {
	matchAll := func(list, arguments []*types.Type) {
		if len(list) == len(arguments) {
			for index := range list {
				i.match(list[index], arguments[index], true)
			}
		}
	}
	switch {
	case !t.HasParameters():
	case argument.Kind == types.Nil:
		i.dynamic = true
	case slices.Contains(i.generic.Parameters, t):
		i.add(t, argument, inside)
	case argument.Kind == types.Any:
		i.dynamic = true
	case t.Kind == types.Optional:
		i.match(t.Element, base(argument), inside)
	case t.Instance != nil:
		if argument.Instance != nil && argument.Instance.Generic == t.Instance.Generic {
			matchAll(t.Instance.Arguments, argument.Instance.Arguments)
		}
	case t.Kind != argument.Kind:
	case t.Kind == types.Array || t.Kind == types.Channel:
		i.match(t.Element, argument.Element, true)
	case t.Kind == types.Map:
		i.match(t.Key, argument.Key, true)
		i.match(t.Element, argument.Element, true)
	case t.Kind == types.Function:
		matchAll(t.Parameters, argument.Parameters)
		matchAll(t.Results, argument.Results)
	case t.Kind == types.Task || t.Kind == types.Iterator:
		matchAll(t.Results, argument.Results)
	}
}

// add records that a type parameter should be the given type. If several
// arguments say something about it, it is the type to which all of them can be
// assigned.
func (i *inference) add(parameter, t *types.Type, inside bool) {
	known := i.found[parameter]
	switch {
	case i.exact[parameter]:
	case inside || known == nil || t.Kind == types.Any:
		i.found[parameter] = t
		i.exact[parameter] = inside
	case types.Assignable(t, known): // also if known is any
	case types.Assignable(known, t):
		i.found[parameter] = t
	default:
		i.conflict(parameter, known, t)
		i.found[parameter] = types.AnyType // to avoid other errors
	}
}

// supports reports whether an arithmetic operator can be applied to two values
// of a type parameter, giving a value of the same type. All the types that it
// can stand for must allow it.
func supports(operator token.Kind, parameter *types.Type) bool {
	variants := parameter.Variants()
	return variants != nil && !slices.ContainsFunc(variants, func(t *types.Type) bool {
		return operatorResult(operator, t, t) != t
	})
}
