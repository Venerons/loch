package interp

import (
	"fmt"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// executor executes a statement, during the call to which the frame belongs. As
// for expressions, each statement is translated only once: see evaluator.
type executor func(f *frame) outcome

// outcome tells how the execution of a statement ended, so that the enclosing
// statements know whether to go on. The zero value means that the statement
// reached its end.
type outcome struct {
	kind  outcomeKind
	label string // for break and continue; may be empty
}

type outcomeKind uint8

const (
	completed outcomeKind = iota
	broken                // break
	continued             // continue
	returned              // return, whose results are in the frame
)

// refersTo reports whether a break or continue is directed to the statement
// with the given label.
func (o outcome) refersTo(label string) bool {
	return o.label == "" || o.label == label
}

// afterClause returns the outcome of a switch or select statement with the given
// label, from that of the chosen clause.
func (o outcome) afterClause(label string) outcome {
	if o.kind == broken && o.refersTo(label) {
		return outcome{}
	}
	return o
}

// afterIteration tells whether a loop with the given label must stop, from the
// outcome of an iteration. In this case, it also returns the outcome of the loop.
func (o outcome) afterIteration(label string) (result outcome, stop bool) {
	switch {
	case o.kind == completed, o.kind == continued && o.refersTo(label):
		return outcome{}, false
	case o.kind == broken && o.refersTo(label):
		return outcome{}, true
	}
	// A return, or a jump to an enclosing statement.
	return o, true
}

// translateStatement returns the executor of a statement.
func (in *Interpreter) translateStatement(statement ast.Stmt) executor {
	switch n := statement.(type) {
	case *ast.VarDecl:
		return in.translateVariables(n)
	case *ast.VarGroup:
		var list []executor
		for _, declaration := range n.Decls {
			list = append(list, in.translateVariables(declaration))
		}
		return sequence(list)
	case *ast.FunctionDecl:
		return func(f *frame) outcome { in.declareFunction(n, f); return outcome{} }
	case *ast.ExprStmt:
		return in.translateExpression(n.Expr)
	case *ast.Assignment:
		return in.translateAssignment(n)
	case *ast.Update:
		return in.translateUpdate(n)
	case *ast.Block:
		return in.translateBlock(n)
	case *ast.If:
		return in.translateIf(n)
	case *ast.Switch:
		return in.translateSwitch(n)
	case *ast.TypeSwitch:
		return in.translateTypeSwitch(n)
	case *ast.Select:
		return in.translateSelect(n)
	case *ast.For:
		return in.translateFor(n)
	case *ast.ForIn:
		return in.translateForIn(n)
	case *ast.Break:
		o := outcome{kind: broken, label: n.Label}
		return func(*frame) outcome { return o }
	case *ast.Continue:
		o := outcome{kind: continued, label: n.Label}
		return func(*frame) outcome { return o }
	case *ast.Return:
		return in.translateReturn(n)
	case *ast.Yield:
		return in.translateYield(n)
	case *ast.Throw:
		pos, value := n.Pos(), in.translate(n.Value)
		return func(f *frame) outcome {
			v := value(f)
			if !hasType(v, types.ErrorType) {
				throw(pos, types.TypeError, "cannot throw %s: it is not an error", v.typeName())
			}
			throwValue(pos, v)
			return outcome{}
		}
	case *ast.Try:
		return in.translateTry(n)
	case *ast.Defer:
		return in.translateDefer(n)
	case *ast.TypeDecl, *ast.MethodDecl:
		// The checker has examined the types, and declareAll the methods.
		return sequence(nil)
	}
	panic(fmt.Sprintf("unexpected statement %T", statement))
}

// translateInit translates the statement that can precede the condition of an
// if, or the value of a switch. If it is missing, the executor does nothing.
func (in *Interpreter) translateInit(statement ast.Stmt) executor {
	if statement == nil {
		return sequence(nil)
	}
	return in.translateStatement(statement)
}

func (in *Interpreter) translateBlock(n *ast.Block) executor {
	var list []executor
	for _, statement := range n.Statements {
		list = append(list, in.translateStatement(statement))
	}
	body := sequence(list)
	if n.HasDefer { // most blocks do not need this extra work
		return func(f *frame) outcome { return in.withDeferred(f, body) }
	}
	return body
}

// sequence returns an executor that executes some others in order.
func sequence(list []executor) executor {
	switch len(list) {
	case 0:
		return func(*frame) outcome { return outcome{} }
	case 1:
		return list[0]
	}
	return func(f *frame) outcome {
		for _, execute := range list {
			if o := execute(f); o.kind != completed {
				return o
			}
		}
		return outcome{}
	}
}

// translateDefer translates a defer statement. The function and its arguments
// are evaluated when it is executed, but the call happens when the block ends.
func (in *Interpreter) translateDefer(n *ast.Defer) executor {
	pos, call := n.Call.Pos(), in.translateCall(n.Call)
	return func(f *frame) outcome {
		c := call(f)
		f.deferred = append(f.deferred, func() { in.results(pos, c) })
		return outcome{}
	}
}

// withDeferred executes the body of a block, then the calls deferred by it, the
// last one first. It does so also if the body throws an exception, which
// continues to propagate afterwards. An exception thrown by a deferred call
// replaces the previous one, and does not prevent the other calls.
func (in *Interpreter) withDeferred(f *frame, body executor) outcome {
	outer := f.deferred // of the enclosing block, which goes on after this one
	f.deferred = nil
	var o outcome
	thrown := in.attempt(func() { o = body(f) })
	for len(f.deferred) > 0 {
		last := len(f.deferred) - 1
		deferred := f.deferred[last]
		f.deferred = f.deferred[:last]
		if err := in.attempt(deferred); err != nil {
			thrown = err
		}
	}
	f.deferred = outer
	if thrown != nil {
		panic(thrown)
	}
	return o
}

func (in *Interpreter) translateTry(n *ast.Try) executor {
	type clause struct {
		static  *types.Type
		declare setter
		body    executor
	}
	body, clauses := in.translateBlock(n.Body), make([]clause, len(n.Catches))
	for i, c := range n.Catches {
		clauses[i] = clause{c.Static, declaration(c.Location), in.translateBlock(c.Body)}
	}
	return func(f *frame) outcome {
		var o outcome
		thrown := in.attempt(func() { o = body(f) })
		if thrown == nil {
			return o
		}
		for _, c := range clauses {
			if hasType(thrown.value, f.actual(c.static)) {
				c.declare(f, thrown.value)
				return c.body(f)
			}
		}
		panic(thrown)
	}
}

// translateReturn translates a return statement, which leaves the values in the
// frame. A function without result types that returns a value somewhere always
// has one result, which is nil if no value is given.
func (in *Interpreter) translateReturn(n *ast.Return) executor {
	const where = "the result of the function"
	end := outcome{kind: returned}
	switch {
	case len(n.Values) == 0:
		return func(*frame) outcome { return end }
	case n.Count == 1:
		pos, value := n.Values[0].Pos(), in.translateValue(n.Values[0], n.Pos())
		return func(f *frame) outcome {
			f.result = store(pos, value(f), f.function.typ.Results[0], where)
			return end
		}
	}
	positions, values := positionsOf(n.Values), in.translateExactly(n.Count, n.Pos(), n.Values)
	return func(f *frame) outcome {
		f.results = values(f)
		storeEach(positions, f.results, f.function.typ.Results, where)
		return end
	}
}

// storeEach applies store to a list of values. If they are the results of a
// single call, there is only its position.
func storeEach(positions []token.Position, values []Value, list []*types.Type, where string) {
	for i, t := range list {
		values[i] = store(positions[min(i, len(positions)-1)], values[i], t, where)
	}
}

func (in *Interpreter) translateYield(n *ast.Yield) executor {
	positions, values := positionsOf(n.Values), in.translateExactly(n.Count, n.Pos(), n.Values)
	return func(f *frame) outcome {
		list := values(f)
		storeEach(positions, list, f.iterator.typ.Results, "the iterator")
		if !f.iterator.yield(list) {
			return outcome{kind: returned}
		}
		return outcome{}
	}
}

func (in *Interpreter) translateIf(n *ast.If) executor {
	condition, then := in.translateCondition(n.Condition), in.translateBlock(n.Then)
	otherwise := in.translateInit(n.Else)
	choose := func(f *frame) outcome {
		if condition(f) {
			return then(f)
		}
		return otherwise(f)
	}
	if n.Init == nil {
		return choose
	}
	init := in.translateStatement(n.Init)
	return func(f *frame) outcome {
		init(f)
		return choose(f)
	}
}

func (in *Interpreter) translateSwitch(n *ast.Switch) executor {
	type clause struct {
		matches []func(f *frame, value Value) bool // for each item
		body    executor
	}
	init, value, label := in.translateInit(n.Init), constant(nilValue), n.Label
	if n.Value != nil {
		value = in.translate(n.Value)
	}
	var clauses []clause
	byDefault := sequence(nil) // the default clause can be anywhere, but it is considered last
	for _, c := range n.Cases {
		body := in.translateBlock(c.Body)
		if c.Default {
			byDefault = body
			continue
		}
		translated := clause{body: body}
		for _, item := range c.Items {
			translated.matches = append(translated.matches, in.translateItem(item, n.Value != nil))
		}
		clauses = append(clauses, translated)
	}
	return func(f *frame) outcome {
		init(f)
		v := value(f)
		for i := range clauses {
			for _, matches := range clauses[i].matches {
				if matches(f, v) {
					return clauses[i].body(f).afterClause(label)
				}
			}
		}
		return byDefault(f).afterClause(label)
	}
}

// translateItem translates an item of a clause of a switch. The function it
// returns reports whether the item matches the value of the switch. If the
// switch has no value, the item is a condition.
func (in *Interpreter) translateItem(item ast.Expr, hasValue bool) func(f *frame, value Value) bool {
	if r, isRange := item.(*ast.Range); isRange {
		limits := in.translateRange(r)
		return func(f *frame, value Value) bool {
			low, high := limits(f)
			return inRange(value, low, high)
		}
	}
	if !hasValue {
		condition := in.translateCondition(item)
		return func(f *frame, _ Value) bool { return condition(f) }
	}
	pos, other := item.Pos(), in.translate(item)
	return func(f *frame, value Value) bool { return in.equal(pos, value, other(f)) }
}

func (in *Interpreter) translateTypeSwitch(n *ast.TypeSwitch) executor {
	type clause struct {
		types   []*types.Type
		declare setter
		body    executor
	}
	init, value, label := in.translateInit(n.Init), in.translate(n.Value), n.Label
	var clauses []clause
	var byDefault *clause // considered last, wherever it is
	for _, c := range n.Cases {
		translated := clause{c.Static, declaration(c.Location), in.translateBlock(c.Body)}
		if c.Default {
			byDefault = &translated
		} else {
			clauses = append(clauses, translated)
		}
	}
	return func(f *frame) outcome {
		init(f)
		v := value(f)
		chosen := byDefault
		for i := range clauses {
			if slices.ContainsFunc(clauses[i].types, func(t *types.Type) bool { return hasType(v, f.actual(t)) }) {
				chosen = &clauses[i]
				break
			}
		}
		if chosen == nil {
			if n.Complete {
				// The value is of a type parameter whose constraint is a union,
				// and the type argument is any.
				throw(n.Value.Pos(), types.TypeError, "the value is %s, which is none of the types of the switch", v.typeName())
			}
			return outcome{}
		}
		chosen.declare(f, v)
		return chosen.body(f).afterClause(label)
	}
}

func (in *Interpreter) translateSelect(n *ast.Select) executor {
	type clause struct {
		pos            token.Position // of the channel
		channel, value evaluator      // value is nil to receive
		valuePos       token.Position
		declare        setter
		body           executor
	}
	pos, label := n.Pos(), n.Label
	var clauses []clause
	var byDefault executor
	for _, c := range n.Cases {
		body := in.translateBlock(c.Body)
		if c.Default {
			byDefault = body
			continue
		}
		translated := clause{pos: c.Channel.Pos(), channel: in.translate(c.Channel), declare: declaration(c.Location), body: body}
		if c.Value != nil {
			translated.value, translated.valuePos = in.translate(c.Value), c.Value.Pos()
		}
		clauses = append(clauses, translated)
	}
	return func(f *frame) outcome {
		operations := make([]operation, len(clauses))
		for i := range clauses {
			c := &clauses[i]
			channel := c.channel(f)
			switch channel.kind() {
			case types.Channel:
			case types.Nil:
				throw(c.pos, types.NilError, "a case of select requires a channel, not nil")
			default:
				throw(c.pos, types.TypeError, "a case of select requires a channel, not %s", channel.typeName())
			}
			operations[i].channel = channel.asChannel()
			if c.value != nil {
				operations[i].isSend = true
				operations[i].value = store(c.valuePos, c.value(f), channel.typ.Element, "the channel")
			}
		}

		index, value, ok := in.choose(pos, operations, byDefault == nil)
		if index < 0 {
			return byDefault(f).afterClause(label)
		}
		chosen := &clauses[index]
		if operations[index].isSend && !ok {
			throw(chosen.pos, types.ChannelError, "cannot send on a closed channel")
		}
		chosen.declare(f, value)
		return chosen.body(f).afterClause(label)
	}
}
