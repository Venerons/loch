package checker

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

func (c *Checker) statements(list []ast.Stmt, s *scope) {
	for _, statement := range list {
		c.statement(statement, s)
	}
}

func (c *Checker) statement(statement ast.Stmt, s *scope) {
	switch n := statement.(type) {
	case *ast.VarDecl:
		c.declareVariables(n, s)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			c.declareVariables(declaration, s)
		}
	case *ast.FunctionDecl:
		// Those at the top level have already been declared by declareAll.
		if !s.isModule {
			c.declareFunction(n, s)
		}
	case *ast.TypeDecl:
		if !s.isModule {
			for _, t := range c.declareTypes([]*ast.TypeDecl{n}, s) {
				if t.HasParameters() {
					c.fail(n.Pos(), "a type declared in a function cannot mention the type parameters of the function")
				}
			}
		}
	case *ast.ExprStmt:
		switch expr := n.Expr.(type) {
		case *ast.Call:
			c.call(expr, s)
		case *ast.OptionalChain:
			c.chainStatement(expr, s)
		default:
			c.expression(expr, s) // in the interactive session
		}
	case *ast.Assignment:
		var targets []*types.Type
		for _, target := range n.Targets {
			targets = append(targets, c.target(target, s))
		}
		values := c.assign(n.Pos(), targets, n.Values, s)
		for i, target := range n.Targets {
			c.assigned(target, values[i], s)
		}
	case *ast.Update:
		c.update(n, s)
	case *ast.Block:
		c.statements(n.Statements, newScope(s))
	case *ast.If:
		c.ifStatement(n, s)
	case *ast.Switch:
		c.switchStatement(n, s)
	case *ast.TypeSwitch:
		c.typeSwitch(n, s)
	case *ast.Select:
		c.selectStatement(n, s)
	case *ast.For:
		c.forStatement(n, s)
	case *ast.ForIn:
		c.forIn(n, s)
	case *ast.Break:
		target := c.jumpTarget(n.Label, false)
		target.breaks = join(target.breaks, c.flow)
		c.flow.unreachable = true
	case *ast.Continue:
		target := c.jumpTarget(n.Label, true)
		target.continues = join(target.continues, c.flow)
		c.flow.unreachable = true
	case *ast.Return:
		c.returnStatement(n, s)
		c.flow.unreachable = true
	case *ast.Yield:
		c.yieldStatement(n, s)
	case *ast.Throw:
		t := c.present(n.Value, c.expression(n.Value, s), s)
		if !types.Assignable(t, types.ErrorType) {
			c.fail(n.Pos(), "cannot throw %s: it is not an error (%s)",
				describe(n.Value, t), whyNotImplemented(t, types.ErrorType))
		}
		c.flow.unreachable = true
	case *ast.Try:
		c.try(n, s)
	case *ast.Defer:
		c.delayedCall(n.Pos(), "defer", n.Call, s)
	}
}

func (c *Checker) declareVariables(n *ast.VarDecl, s *scope) {
	// The types that the values must have; nil means any type.
	wanted := make([]*types.Type, len(n.Names))
	// A short declaration may include variables that already exist, if at least
	// one is new: those are simply assigned.
	exists := make([]bool, len(n.Names))
	anyNew := false
	for i, name := range n.Names {
		if n.Short && s.symbols[name.Name] != nil {
			exists[i] = true
			wanted[i] = c.target(name, s)
			continue
		}
		anyNew = anyNew || name.Name != "_"
	}
	if n.Short && !anyNew {
		c.fail(n.Pos(), "no new variables on the left of :=")
	}
	if n.Type != nil {
		t := c.resolve(n.Type, s)
		for i := range wanted {
			wanted[i] = t
		}
	}

	var values []*types.Type
	if n.Values != nil {
		values = c.assign(n.Pos(), wanted, n.Values, s)
	}
	// The variables are declared at the end: in "var x = x", the second x is a
	// different variable.
	n.Static = make([]*types.Type, len(n.Names))
	for i, name := range n.Names {
		t := wanted[i]
		if t == nil {
			t = types.AnyType // also if the initial value is nil
			if values != nil && values[i] != types.NilType {
				t = values[i]
			} else if name.Name != "_" {
				c.implicitAny(name.Pos(), "the variable %s has neither a type nor a value from which to infer it", name.Name)
			}
		}
		n.Static[i] = t
		if !exists[i] {
			c.declareVariable(name, t, s)
		}
		if values != nil {
			c.assigned(name, values[i], s)
		} else if t.Kind != types.Any && s.isModule {
			c.fail(name.Pos(), "%s must have an initial value, because it is a module variable of type %v", name.Name, t)
		} else if sym := findVariable(name, s); sym != nil && t.Kind != types.Any {
			c.flow.unassigned = with(c.flow.unassigned, sym, true)
		}
	}
}

// assign checks a list of values given to variables, or to something similar,
// of the given types. If one of these is nil, any value is accepted. It returns
// the types of the values.
func (c *Checker) assign(pos token.Position, wanted []*types.Type, values []ast.Expr, s *scope) []*types.Type {
	if len(values) == len(wanted) {
		result := make([]*types.Type, len(values))
		for i, value := range values {
			if wanted[i] == nil {
				result[i] = c.expression(value, s)
			} else {
				result[i] = c.expect(value, wanted[i], s)
			}
		}
		return result
	}

	// The parser has already counted the values, so there is only one: either a
	// call that returns several results, or a type assertion.
	result := make([]*types.Type, len(wanted))
	for i := range result {
		result[i] = types.AnyType
	}
	switch n := values[0].(type) {
	case *ast.TypeAssertion:
		result = []*types.Type{types.OptionalOf(c.typeAssertion(n, s)), types.BoolType}
	case *ast.Call:
		returned := c.call(n, s)
		switch {
		case returned.unknown:
			// The interpreter will count them.
		case len(returned.types) == 0:
			c.fail(n.Pos(), "the function does not return a value")
		case len(returned.types) != len(wanted):
			c.fail(pos, "the function returns %d values, but %d expected", len(returned.types), len(wanted))
		default:
			result = returned.types
		}
	}
	for i, t := range result {
		if wanted[i] != nil && !types.Assignable(t, wanted[i]) {
			c.mismatch(values[0].Pos(), t.String(), t, wanted[i])
		}
	}
	return result
}

// target returns the type of the values that can be assigned to an expression,
// or nil if any value can.
func (c *Checker) target(expr ast.Expr, s *scope) *types.Type {
	switch n := expr.(type) {
	case *ast.Selector:
		return c.memberTarget(n, s)
	case *ast.Index:
		object := c.present(n.Object, c.expression(n.Object, s), s)
		n.ObjectType = c.certain(object)
		c.key(n, object, "__setindex", s)
		switch object.Kind {
		case types.Array, types.Map:
			return object.Element
		case types.String:
			c.fail(n.Pos(), "strings cannot be modified")
		}
		if m := object.Metamethod("__setindex"); m != nil {
			return m.Parameters[1]
		}
		return types.AnyType
	default:
		name := expr.(*ast.Ident) // the parser accepts nothing else
		if name.Name == "_" {
			return nil
		}
		sym := c.find(name.Pos(), name.Name, s)
		switch {
		case sym == nil:
			return types.AnyType
		case sym.imported:
			c.fail(name.Pos(), "cannot assign to %s: it belongs to another module", name.Name)
		case sym.kind != variableSymbol:
			c.fail(name.Pos(), "cannot assign to %s: it is not a variable", name.Name)
		default:
			sym.assignments.anywhere = true
			if sym.owner != s.currentFunction() {
				sym.assignments.elsewhere = true
			}
			return sym.typ
		}
		return types.AnyType
	}
}

// memberTarget is target for x.name.
func (c *Checker) memberTarget(n *ast.Selector, s *scope) *types.Type {
	if sym := c.moduleMember(n, s); sym != nil {
		c.fail(n.Pos(), "cannot assign to %s: it belongs to another module", n.Name)
		return types.AnyType
	}
	object := c.present(n.Object, c.expression(n.Object, s), s)
	n.ObjectType = c.certain(object)
	return c.fieldOf(n, object)
}

// fieldOf returns the type of the field of an object that a selector refers to,
// when it is assigned.
func (c *Checker) fieldOf(n *ast.Selector, object *types.Type) *types.Type {
	if object.Kind == types.Parameter && object.Constraint.Kind == types.Union {
		object = object.Constraint
	}
	if object.Kind == types.Union {
		t := member(object, n.Name)
		if t == nil {
			c.noMember(n, object)
			return types.AnyType
		}
		mistakes := len(c.errors)
		for _, m := range object.Members {
			if len(c.errors) == mistakes { // one error is enough
				c.fieldOf(n, m)
			}
		}
		return t
	}
	member := object.Member(n.Name)
	switch {
	case object.Kind == types.Any:
	case n.Name == "length" && object.Metamethod("__length") != nil:
		c.fail(n.Pos(), "cannot assign to length: its value is computed by the metamethod __length of %v", object)
	case member != nil && member.IsField:
		return member.Type
	case object.Kind == types.Nil:
		c.fail(n.Pos(), "cannot assign to %s: the value is nil", n.Name)
	case member != nil:
		c.fail(n.Pos(), "cannot assign to %s: it is a method of %v", n.Name, object)
	case object.BuiltinMember(n.Name) != nil && object.IsObject():
		c.fail(n.Pos(), "cannot assign to the built-in member %s: use [%q] for the entry", n.Name, n.Name)
	case object.BuiltinMember(n.Name) != nil:
		c.fail(n.Pos(), "cannot assign to the built-in member %s", n.Name)
	case object.IsObject():
	case object.Kind == types.Struct:
		c.fail(n.Pos(), "%v has no field %s", object, n.Name)
	default:
		c.noMember(n, object)
	}
	return types.AnyType
}

// update checks "target op= value".
func (c *Checker) update(n *ast.Update, s *scope) {
	errors := len(c.errors)
	target := c.target(n.Target, s)
	if len(c.errors) > errors {
		c.expression(n.Value, s)
		return
	}
	// The current value may have a different type: the one of an entry of a map
	// is optional, and a variable may have been narrowed.
	current := c.present(n.Target, c.expression(n.Target, s), s)
	// A numeric literal takes the type of the target if it can: otherwise, b++
	// would not be possible if b is a byte, since byte + int is an int.
	value := types.AnyType
	if literal := literalType(n.Value, current); literal != nil {
		value = literal
	} else {
		value = c.rightOperand(n.Operator, current, n.Value, s)
	}
	if n.IsStep && current.Kind != types.Any && !current.IsNumeric() {
		c.fail(n.Pos(), "++ and -- can only be applied to numbers, not to %v", current)
		return
	}
	n.Operands = c.certain(operandsType(current, value))
	result := c.operation(n.Pos(), n.Operator, current, value)
	if target != nil && !types.Assignable(result, target) {
		c.fail(n.Pos(), "cannot use %v as %v", result, target)
	}
	c.updated(n.Target, result, s)
}

// condition checks an expression that must be a bool, and returns what is known
// when it is true and when it is false.
func (c *Checker) condition(expr ast.Expr, s *scope) (yes, no flow) {
	t, yes, no := c.branches(expr, s)
	if t = c.present(expr, t, s); t.Kind != types.Bool && t.Kind != types.Any {
		c.fail(expr.Pos(), "a condition must be a bool, not %v", t)
	}
	return yes, no
}

func (c *Checker) ifStatement(n *ast.If, s *scope) {
	s = newScope(s) // for the variables declared by Init
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	yes, no := c.condition(n.Condition, s)
	c.flow = yes
	c.statement(n.Then, s)
	afterThen := c.flow
	c.flow = no
	if n.Else != nil {
		c.statement(n.Else, s)
	}
	c.flow = join(afterThen, c.flow)
}

func (c *Checker) switchStatement(n *ast.Switch, s *scope) {
	s = newScope(s)
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	var value *types.Type
	if n.Value != nil {
		value = c.expression(n.Value, s)
	}

	end := unreachable // the flow at the end of the clauses
	target := c.inTarget(n.Label, false, func() {
		var last *ast.Case // the default clause is considered last
		for _, clause := range n.Cases {
			if clause.Default {
				last = clause
				continue
			}
			// The clause is executed if one of its items matches; otherwise,
			// the execution goes on with the next one.
			matched := unreachable
			for _, item := range clause.Items {
				yes, no := c.caseItem(n, item, value, s)
				matched = join(matched, yes)
				c.flow = no
			}
			next := c.flow
			c.flow = matched
			c.statement(clause.Body, s)
			end = join(end, c.flow)
			c.flow = next
		}
		if last != nil {
			c.statement(last.Body, s)
		}
		end = join(end, c.flow)
	})
	c.flow = join(end, target.breaks)
}

// caseItem checks an item of a case, given the type of the value of the switch,
// or nil if it has none. It returns what is known when the item matches and
// when it does not.
func (c *Checker) caseItem(n *ast.Switch, item ast.Expr, value *types.Type, s *scope) (yes, no flow) {
	r, isRange := item.(*ast.Range)
	switch {
	case isRange:
		c.rangeExpression(r, s)
		if value == nil {
			c.fail(r.Pos(), "a condition must be a bool, not a range")
		} else if t := base(value); !t.IsNumeric() && !comparable(t, types.IntType) {
			c.fail(r.Pos(), "a range contains integers, and cannot match %v", value)
		}
		return c.flow, c.flow
	case value == nil:
		return c.condition(item, s)
	default:
		comparison := &ast.Binary{At: ast.At{Position: item.Pos()}, Operator: token.Equal, Left: n.Value, Right: item}
		return c.equality(comparison, s)
	}
}

func (c *Checker) typeSwitch(n *ast.TypeSwitch, s *scope) {
	s = newScope(s)
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	value := c.expression(n.Value, s)
	if !hasDynamicType(value) {
		c.fail(n.Value.Pos(), "a type switch requires a value of type any, or of an interface or union type, not %v", value)
		value = types.AnyType
	}

	// complete is true if one of the clauses is always executed.
	complete := false
	others := remaining{null: value.Kind == types.Optional || value.Kind == types.Any}
	if u := bound(base(value)); u.Kind == types.Union {
		others.members = slices.Clone(u.Members)
	}
	isUnion := base(value).Kind == types.Union
	for _, clause := range n.Cases {
		c.typeCase(clause, value, s)
		complete = complete || clause.Default
		for _, t := range clause.Static {
			others.exclude(t)
		}
	}
	n.Complete = false
	if !complete && bound(base(value)).Kind == types.Union && others.isEmpty() {
		complete, n.Complete = true, true
	}
	if isUnion {
		for _, clause := range n.Cases {
			if clause.Default && len(others.members) > 0 {
				clause.Variable = variantType(others.members, others.null)
			}
		}
	}

	start, end := c.flow, unreachable
	target := c.inTarget(n.Label, false, func() {
		for _, clause := range n.Cases {
			body := newScope(s)
			if n.Name != "" {
				c.declareVariable(&ast.Ident{At: clause.At, Name: n.Name}, clause.Variable, body)
			}
			c.flow = start
			c.statement(clause.Body, body)
			end = join(end, c.flow)
		}
		if !complete {
			end = join(end, start)
		}
	})
	c.flow = join(end, target.breaks)
}

// typeCase checks the types of a clause of a type switch, and finds the type of
// the variable in the clause.
func (c *Checker) typeCase(clause *ast.TypeCase, value *types.Type, s *scope) {
	clause.Static = nil
	clause.Variable = value
	var listed []*types.Type // all but nil
	for _, typ := range clause.Types {
		if isNil(typ) {
			switch value.Kind {
			case types.Optional, types.Any, types.Parameter:
			default:
				c.fail(typ.Pos(), "a value of type %v is never nil", value)
			}
			clause.Static = append(clause.Static, types.NilType)
			continue
		}
		t := c.resolve(typ, s)
		c.possibleType(typ.Pos(), value, t)
		clause.Static = append(clause.Static, t)
		listed = append(listed, t)
		if len(clause.Types) == 1 {
			clause.Variable = t
		}
	}
	if base(value).Kind == types.Union && len(clause.Types) > 1 && len(listed) > 0 {
		clause.Variable = variantType(listed, len(listed) < len(clause.Types))
	}
}

func (c *Checker) selectStatement(n *ast.Select, s *scope) {
	// All the channels and the values are evaluated before choosing a clause.
	for _, clause := range n.Cases {
		if !clause.Default {
			c.selectCase(clause, s)
		}
	}
	// One of the clauses is always executed: a select without clauses, or whose
	// clauses all end with return, is never left.
	start, end := c.flow, unreachable
	target := c.inTarget(n.Label, false, func() {
		for _, clause := range n.Cases {
			body := newScope(s)
			if clause.Name != "" {
				c.declareVariable(&ast.Ident{At: clause.At, Name: clause.Name}, clause.Variable, body)
			}
			c.flow = start
			c.statement(clause.Body, body)
			end = join(end, c.flow)
		}
	})
	c.flow = join(end, target.breaks)
}

// selectCase checks the operation of a clause, and finds the type of the
// variable that receives the value.
func (c *Checker) selectCase(clause *ast.SelectCase, s *scope) {
	channel := c.present(clause.Channel, c.expression(clause.Channel, s), s)
	element := channel.Element
	if channel.Kind != types.Channel {
		if channel.Kind != types.Any {
			c.fail(clause.Channel.Pos(), "a case of select requires a channel, not %v", channel)
		}
		element = types.AnyType
	}
	clause.Variable = types.OptionalOf(element)
	if clause.Value != nil {
		c.expect(clause.Value, element, s)
	}
}

func (c *Checker) forStatement(n *ast.For, s *scope) {
	s = newScope(s)
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	c.forgetAssigned(s, n.Body, n.Post)
	yes, no := c.flow, unreachable // a loop without condition never ends by itself
	if n.Condition != nil {
		yes, no = c.condition(n.Condition, s)
	}
	target := c.inTarget(n.Label, true, func() {
		c.flow = yes
		c.statement(n.Body, s)
	})
	if n.Post != nil {
		c.flow = join(c.flow, target.continues)
		c.statement(n.Post, s)
	}
	c.flow = join(no, target.breaks)
}

// rangeExpression checks the limits of a range.
func (c *Checker) rangeExpression(n *ast.Range, s *scope) {
	c.integer(n.Low, "the start of a range", s)
	c.integer(n.High, "the end of a range", s)
}

func (c *Checker) forIn(n *ast.ForIn, s *scope) {
	// A loop with one variable takes the value called single, one with two
	// variables takes the pair.
	single, first, second := types.AnyType, types.AnyType, types.AnyType
	if r, isRange := n.Value.(*ast.Range); isRange {
		c.rangeExpression(r, s)
		single = types.IntType
	} else {
		t := c.present(n.Value, c.expression(n.Value, s), s)
		if m := t.Metamethod("__iter"); m != nil {
			t = m.Results[0]
		}
		switch t.Kind {
		case types.Any:
		case types.Array:
			single, first, second = t.Element, types.IntType, t.Element
		case types.String:
			single, first, second = types.StringType, types.IntType, types.StringType
		case types.Map:
			single, first, second = t.Key, t.Key, t.Element
		case types.Channel:
			single = t.Element
			if len(n.Names) == 2 {
				c.fail(n.Names[1].Pos(), "a channel gives only one value for each iteration")
			}
		case types.Iterator:
			switch {
			case len(t.Results) == 1:
				single = t.Results[0]
				if len(n.Names) == 2 {
					c.fail(n.Names[1].Pos(), "the iterator gives only one value for each iteration")
				}
			case len(n.Names) == 1:
				c.fail(n.Names[0].Pos(), "the iterator gives two values for each iteration: use _ to ignore one of them")
			default:
				first, second = t.Results[0], t.Results[1]
			}
		default:
			c.fail(n.Value.Pos(), "cannot iterate over %v", t)
		}
	}

	s = newScope(s)
	n.Static = []*types.Type{single}
	if len(n.Names) == 2 {
		n.Static = []*types.Type{first, second}
	}
	for i, name := range n.Names {
		c.declareVariable(name, n.Static[i], s)
	}
	c.forgetAssigned(s, n.Body)
	start := c.flow // the loop can end before any iteration
	target := c.inTarget(n.Label, true, func() { c.statement(n.Body, s) })
	c.flow = join(start, target.breaks)
}

func (c *Checker) returnStatement(n *ast.Return, s *scope) {
	function := s.currentFunction()
	_, isCall := onlyCall(n.Values)
	switch {
	case function.yields != nil:
		if len(n.Values) > 0 {
			c.fail(n.Pos(), "an iterator function cannot return a value: use yield to produce it")
		}
	case len(n.Values) == 0 && (function.untyped || len(function.results) == 0):
		// An untyped function that also returns values returns nil here.
	case len(n.Values) == 0:
		c.fail(n.Pos(), "the function must return %d values", len(function.results))
	case function.untyped && len(n.Values) > 1:
		c.fail(n.Pos(), "a function that returns several values must declare their types")
	case !isCall && len(n.Values) != len(function.results):
		c.fail(n.Pos(), "the function returns %d values, but %d expected", len(n.Values), len(function.results))
	default:
		c.assign(n.Pos(), function.results, n.Values, s)
	}
}

func (c *Checker) yieldStatement(n *ast.Yield, s *scope) {
	wanted := s.currentFunction().yields
	if _, isCall := onlyCall(n.Values); !isCall && len(n.Values) != len(wanted) {
		c.fail(n.Pos(), "yield has %d values, but the iterator gives %d for each iteration", len(n.Values), len(wanted))
		return
	}
	c.assign(n.Pos(), wanted, n.Values, s)
}

func (c *Checker) try(n *ast.Try, s *scope) {
	start := c.flow
	c.statement(n.Body, s)
	end := c.flow
	for _, clause := range n.Catches {
		t := types.ErrorType
		if clause.Type != nil {
			t = c.resolve(clause.Type, s)
			members := []*types.Type{t}
			if t.Kind == types.Union {
				members = t.Members
			}
			for _, member := range members {
				if member.Kind != types.Interface && !types.Assignable(member, types.ErrorType) {
					c.fail(clause.Type.Pos(), "%v is not a type of error", member)
					t = types.AnyType
				}
			}
		}
		clause.Static = t
		body := newScope(s)
		if clause.Name != "" {
			c.declareVariable(&ast.Ident{At: clause.At, Name: clause.Name}, t, body)
		}
		// The exception may have been thrown by any part of the block.
		c.flow = start
		c.forgetAssigned(s, n.Body)
		c.statement(clause.Body, body)
		end = join(end, c.flow)
	}
	c.flow = end
}
