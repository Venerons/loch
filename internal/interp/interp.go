// Package interp executes Loch programs. Each kind of statement corresponds to a
// method that executes it, visiting the nodes of the syntax tree that it
// contains. The expressions, instead, are translated into Go functions, which
// are then called whenever their value is needed: see evaluator.
//
// Programs must first be verified by the package checker, which also records in
// the syntax tree the types needed here. The interpreter does not trust it
// blindly, though: what comes from dynamic code can only be verified when it is
// executed.
package interp

import (
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// maxCallDepth is the maximum number of nested function calls. Without a limit,
// a function that calls itself forever would exhaust the memory available to
// the interpreter, which Go does not allow to handle as an ordinary error.
const maxCallDepth = 10_000

// Interpreter executes programs.
type Interpreter struct {
	// These can be set before executing a program.
	Arguments   []string       // of the program; none by default
	Input       *Input         // the standard input; empty by default
	ErrorOutput io.Writer      // the standard error; the same as output by default
	Location    *time.Location // the time zone of std/time; that of the computer by default

	started     time.Time // when the interpreter was created
	output      io.Writer
	predeclared *namespace
	session     *namespace // the module of the interactive session, if there is one

	scheduler
	failed []*Task // the tasks ended with an exception that can be waited for

	// methods contains the methods of the declared types.
	methods map[*types.Type]map[string]*Function

	// standardModules contains the modules of the standard library that have no
	// source code, being closely tied to the interpreter. libraryFunctions
	// contains the functions that the others declare without a body.
	standardModules  map[string]*Module
	libraryFunctions map[string]map[string]nativeFunction
	modules          map[*loader.Module]*Module // the modules already executed

	codes map[*ast.FunctionLit]*code // see codeOf
	// translations contains the evaluators of the expressions that belong to a
	// statement: see translated.
	translations map[ast.Node]any
}

// call is a call to a function written in Loch, or the import of a file.
type call struct {
	name string         // empty for imports
	pos  token.Position // of the call
}

// New creates an interpreter that writes the output of programs to output.
func New(output io.Writer) *Interpreter {
	in := &Interpreter{
		Input:       NewInput(strings.NewReader("")),
		ErrorOutput: output,
		Location:    time.Local,

		started:   time.Now(),
		output:    output,
		scheduler: newScheduler(),
		methods:   make(map[*types.Type]map[string]*Function),
		modules:   make(map[*loader.Module]*Module),

		codes:        make(map[*ast.FunctionLit]*code),
		translations: make(map[ast.Node]any),
	}
	in.predeclared = in.newPredeclared()
	in.standardModules = map[string]*Module{
		"std/errors": in.newErrorsModule(),
		"std/sync":   {}, // it only contains types, which the checker takes care of
	}
	in.libraryFunctions = in.library()
	return in
}

// Run executes a program that has been checked. The error it returns is an
// *Exception if it is an exception that the program has not caught, a *Deadlock,
// or a *token.Error if it is a mistake in the program found during the
// execution. There can be several, joined by errors.Join: see Close. If the
// program has called os.exit, the error is an *Exit, and it is the only one.
func (in *Interpreter) Run(main *loader.Module) error {
	err := in.runModule(main, newNamespace())
	if _, ok := err.(*Exit); ok {
		return err
	}
	return errors.Join(err, in.Close())
}

// Close ends the program. It returns the exceptions of the tasks that nobody has
// waited for, which would otherwise go unnoticed.
func (in *Interpreter) Close() error {
	return errors.Join(in.unobserved()...)
}

// RunEntry executes an entry of the interactive session. All the entries belong
// to the same module. The values of expressions are printed. The tasks that have
// not ended continue when one of the following entries waits for something. At
// the end of the session, call Close.
func (in *Interpreter) RunEntry(entry *loader.Module) error {
	if in.session == nil {
		// The functions of the previous entries must see also the variables that
		// hide a predeclared name later. For this reason, here these names are
		// like those of the module, which can be declared again.
		in.session = in.newPredeclared()
	}
	return in.runModule(entry, in.session)
}

func (in *Interpreter) runModule(module *loader.Module, variables *namespace) error {
	in.current.calls, in.current.base = nil, 0
	return untilTermination(func() {
		thrown := in.attempt(func() { in.executeModule(module, variables) })
		if thrown != nil {
			in.describe(thrown)
			panic(termination{thrown})
		}
	})
}

// declareAll declares the methods and functions of a module, which are visible
// everywhere in it, also before their declaration.
func (in *Interpreter) declareAll(statements []ast.Stmt, f *frame) {
	for _, statement := range statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			in.declareFunction(n, f)
		case *ast.MethodDecl:
			receiver := n.Static.Name
			if n.Static.Instance != nil {
				receiver = n.Static.Instance.Generic.Name
			}
			var method *Function
			if name := receiver + "." + n.Name; n.Function.Body == nil {
				method = in.libraryMethod(name, n)
			} else {
				method = in.newFunction(name, n.Function, f)
				method.isMethod = true
			}
			if in.methods[n.Static] == nil {
				in.methods[n.Static] = make(map[string]*Function)
			}
			in.methods[n.Static][n.Name] = method
		}
	}
}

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

func (in *Interpreter) execute(statement ast.Stmt, f *frame) outcome {
	switch n := statement.(type) {
	case *ast.VarDecl:
		in.declareVariables(n, f)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			in.declareVariables(declaration, f)
		}
	case *ast.FunctionDecl:
		in.declareFunction(n, f)
	case *ast.ExprStmt:
		in.executeExpression(n, f)
	case *ast.Assignment:
		in.assign(n, f)
	case *ast.Update:
		target := in.place(n.Target, f)
		current := target.get()
		value := in.evaluate(n.Value, f)
		if n.IsStep && !current.isNumber() { // no metamethod can be used
			throwNotApplicable(n.Pos(), n.Operator, current, value)
		}
		target.set(in.binaryOperation(n.Pos(), n.Operator, current, value))
	case *ast.Block:
		return in.executeBlock(n, f)
	case *ast.If:
		return in.executeIf(n, f)
	case *ast.Switch:
		return in.executeSwitch(n, f)
	case *ast.TypeSwitch:
		return in.executeTypeSwitch(n, f)
	case *ast.Select:
		return in.executeSelect(n, f)
	case *ast.For:
		return in.executeFor(n, f)
	case *ast.ForIn:
		return in.executeForIn(n, f)
	case *ast.Break:
		return outcome{kind: broken, label: n.Label}
	case *ast.Continue:
		return outcome{kind: continued, label: n.Label}
	case *ast.Return:
		in.setResults(n, f)
		return outcome{kind: returned}
	case *ast.Yield:
		return in.yield(n, f)
	case *ast.Throw:
		value := in.evaluate(n.Value, f)
		if !hasType(value, types.ErrorType) {
			throw(n.Pos(), types.TypeError, "cannot throw %s: it is not an error", value.typeName())
		}
		throwValue(n.Pos(), value)
	case *ast.Try:
		return in.executeTry(n, f)
	case *ast.Defer:
		// The function and its arguments are evaluated now, but the call
		// happens when the block ends.
		call := translated(in, n, func() func(*frame) invocation { return in.translateCall(n.Call) })(f)
		f.deferred = append(f.deferred, func() { in.results(n.Call.Pos(), call) })
	}
	return outcome{}
}

// setResults executes a return statement, leaving the values in the frame. A
// function without result types that returns a value somewhere always has one
// result, which is nil if no value is given.
func (in *Interpreter) setResults(n *ast.Return, f *frame) {
	if len(n.Values) == 0 {
		return
	}
	const where = "the result of the function"
	results := f.function.typ.Results
	if len(results) == 1 && len(n.Values) == 1 {
		value := translated(in, n, func() evaluator {
			if call, ok := n.Values[0].(*ast.Call); ok {
				return in.translateSingle(call, n.Pos())
			}
			return in.translate(n.Values[0])
		})
		f.result = store(n.Values[0].Pos(), value(f), results[0], where)
		return
	}
	values := in.evaluateExactly(n, len(results), n.Values, f)
	for i, t := range results {
		values[i] = store(n.Values[min(i, len(n.Values)-1)].Pos(), values[i], t, where)
	}
	f.results = values
}

func (in *Interpreter) executeBlock(block *ast.Block, f *frame) outcome {
	if block.HasDefer { // most blocks do not need this extra work
		return in.withDeferred(f, func() outcome { return in.executeStatements(block.Statements, f) })
	}
	return in.executeStatements(block.Statements, f)
}

func (in *Interpreter) executeStatements(statements []ast.Stmt, f *frame) outcome {
	for _, statement := range statements {
		if o := in.execute(statement, f); o.kind != completed {
			return o
		}
	}
	return outcome{}
}

// withDeferred executes the body of a block, then the calls deferred by it, the
// last one first. It does so also if the body throws an exception, which
// continues to propagate afterwards. An exception thrown by a deferred call
// replaces the previous one, and does not prevent the other calls.
func (in *Interpreter) withDeferred(f *frame, body func() outcome) outcome {
	outer := f.deferred // of the enclosing block, which goes on after this one
	f.deferred = nil
	var o outcome
	thrown := in.attempt(func() { o = body() })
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

func (in *Interpreter) executeTry(n *ast.Try, f *frame) outcome {
	var o outcome
	thrown := in.attempt(func() { o = in.execute(n.Body, f) })
	if thrown == nil {
		return o
	}
	for _, clause := range n.Catches {
		if !hasType(thrown.value, f.actual(clause.Static)) {
			continue
		}
		f.declare(clause.Location, thrown.value)
		return in.executeBlock(clause.Body, f)
	}
	panic(thrown)
}

func (in *Interpreter) declareVariables(n *ast.VarDecl, f *frame) {
	values := make([]Value, len(n.Names)) // nil, if there are no initial values
	if n.Values != nil {
		values = in.evaluateExactly(n, len(n.Names), n.Values, f)
	}
	for i, name := range n.Names {
		// A short declaration may include variables that already exist, which
		// are simply assigned.
		if n.Exists[i] && in.exists(name, f) {
			in.assignVariable(name, values[i], f)
			continue
		}
		value := values[i]
		if n.Values != nil {
			value = storeInVariable(name, value, f.actual(n.Static[i]))
		}
		f.declare(name.Location, value)
	}
}

// exists reports whether a variable that has already been declared in the same
// block really exists. This is not certain only in the interactive session, where
// the declaration may have failed, or the name may be a predeclared one.
func (in *Interpreter) exists(name *ast.Ident, f *frame) bool {
	if name.Location.Kind != ast.Global {
		return true
	}
	v := f.function.module.variables[name.Location.Index]
	return v != nil && !v.predeclared
}

func (in *Interpreter) declareFunction(n *ast.FunctionDecl, f *frame) {
	if n.Function.Body == nil {
		function := &Function{name: n.Name, typ: n.Function.Static, native: in.libraryFunction(n.Pos(), n.Name)}
		f.declare(n.Location, functionValue(function))
		return
	}
	// The variable must exist before the function, which captures it if it
	// calls itself.
	f.declare(n.Location, nilValue)
	function := in.newFunction(n.Name, n.Function, f)
	if v := in.variable(n.Location, f); v != nil { // nil for the blank identifier
		*v = functionValue(function)
	}
}

func (in *Interpreter) assign(n *ast.Assignment, f *frame) {
	// All the values are evaluated before any assignment, so that
	// "a, b = b, a" exchanges the variables.
	var targets []place
	for _, target := range n.Targets {
		targets = append(targets, in.place(target, f))
	}
	values := in.evaluateExactly(n, len(targets), n.Values, f)
	for i, target := range targets {
		target.set(values[i])
	}
}

// place is something that can be assigned to: a variable, a field of a struct,
// an element of an array or an entry of a map. The expressions it is made of, such as a and i in
// a[i], are evaluated only once, when the place is created.
type place struct {
	get func() Value
	set func(Value)
}

func (in *Interpreter) place(target ast.Expr, f *frame) place {
	switch n := target.(type) {
	case *ast.Selector:
		object := in.evaluate(n.Object, f)
		return place{
			get: func() Value { return in.member(n.Pos(), object, n.Name) },
			set: func(v Value) { in.setMember(n.Pos(), object, n.Name, v) },
		}
	case *ast.Index:
		object := in.evaluate(n.Object, f)
		key := in.evaluate(n.Key, f)
		return place{
			get: func() Value { return in.getIndex(n.Pos(), object, key) },
			set: func(v Value) { in.setIndex(n.Pos(), object, key, v) },
		}
	default:
		name := target.(*ast.Ident) // the parser accepts nothing else
		return place{
			get: func() Value { return in.evaluate(name, f) },
			set: func(v Value) { in.assignVariable(name, v, f) },
		}
	}
}

func (in *Interpreter) assignVariable(name *ast.Ident, value Value, f *frame) {
	if name.Name == "_" {
		return
	}
	v := in.variable(name.Location, f)
	if v == nil {
		failUndeclared(name.Pos(), name.Name)
	}
	t := name.Location.Static
	if name.Location.Kind == ast.Global {
		t = f.function.module.variables[name.Location.Index].typ
	}
	*v = storeInVariable(name, value, f.actual(t))
}

// storeInVariable is like store, for the variable with the given name.
func storeInVariable(name *ast.Ident, value Value, t *types.Type) Value {
	result, ok := conform(value, t)
	if !ok {
		throwNotStorable(name.Pos(), value, t, "the variable "+name.Name)
	}
	return result
}

// condition evaluates an expression that must be a bool.
func (in *Interpreter) condition(expr ast.Expr, f *frame) bool {
	return translated(in, expr, func() func(*frame) bool { return in.translateCondition(expr) })(f)
}

func (in *Interpreter) executeIf(n *ast.If, f *frame) outcome {
	if n.Init != nil {
		in.execute(n.Init, f)
	}
	switch {
	case in.condition(n.Condition, f):
		return in.execute(n.Then, f)
	case n.Else != nil:
		return in.execute(n.Else, f)
	}
	return outcome{}
}

func (in *Interpreter) executeSwitch(n *ast.Switch, f *frame) outcome {
	if n.Init != nil {
		in.execute(n.Init, f)
	}
	var value Value
	if n.Value != nil {
		value = in.evaluate(n.Value, f)
	}

	// The default clause can be anywhere, but it is considered last.
	var chosen *ast.Case
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if in.matches(n, clause, value, f) {
			chosen = clause
			break
		}
	}
	if chosen == nil {
		return outcome{}
	}

	return in.executeClause(chosen.Body, n.Label, f)
}

// executeClause executes the chosen clause of a switch with the given label.
func (in *Interpreter) executeClause(body *ast.Block, label string, f *frame) outcome {
	o := in.execute(body, f)
	if o.kind == broken && o.refersTo(label) {
		return outcome{}
	}
	return o
}

func (in *Interpreter) executeTypeSwitch(n *ast.TypeSwitch, f *frame) outcome {
	if n.Init != nil {
		in.execute(n.Init, f)
	}
	value := in.evaluate(n.Value, f)

	var chosen *ast.TypeCase
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if matchesType(clause, value, f) {
			chosen = clause
			break
		}
	}
	if chosen == nil {
		if n.Complete {
			// The value is of a type parameter whose constraint is a union, and
			// the type argument is any.
			throw(n.Value.Pos(), types.TypeError, "the value is %s, which is none of the types of the switch", value.typeName())
		}
		return outcome{}
	}
	f.declare(chosen.Location, value)
	return in.executeClause(chosen.Body, n.Label, f)
}

func matchesType(clause *ast.TypeCase, value Value, f *frame) bool {
	return slices.ContainsFunc(clause.Static, func(t *types.Type) bool { return hasType(value, f.actual(t)) })
}

// matches reports whether one of the items of a clause matches the value.
func (in *Interpreter) matches(n *ast.Switch, clause *ast.Case, value Value, f *frame) bool {
	for _, item := range clause.Items {
		var matched bool
		if r, isRange := item.(*ast.Range); isRange {
			low, high := in.evaluateRange(r, f)
			matched = inRange(value, low, high)
		} else if n.Value == nil {
			matched = in.condition(item, f)
		} else {
			matched = in.equal(item.Pos(), value, in.evaluate(item, f))
		}
		if matched {
			return true
		}
	}
	return false
}

func (in *Interpreter) executeFor(n *ast.For, f *frame) outcome {
	if n.Init != nil {
		in.execute(n.Init, f)
	}
	for n.Condition == nil || in.condition(n.Condition, f) {
		if o, stop := in.executeBody(n.Body, n.Label, f); stop {
			return o
		}
		// Each iteration has its own variables, so that the closures created
		// by the body keep the values of their iteration. The next iteration
		// starts from a copy of the current values. If no function captures a
		// variable, nobody could tell the difference, and there is no copy.
		for _, location := range n.Renewed {
			v := *f.cells[location.Index]
			f.cells[location.Index] = &v
		}
		if n.Post != nil {
			in.execute(n.Post, f)
		}
	}
	return outcome{}
}

// executeBody executes an iteration of the loop with the given label. If stop
// is true the loop must end, with the returned outcome.
func (in *Interpreter) executeBody(body *ast.Block, label string, f *frame) (o outcome, stop bool) {
	o = in.execute(body, f)
	switch {
	case o.kind == completed, o.kind == continued && o.refersTo(label):
		return outcome{}, false
	case o.kind == broken && o.refersTo(label):
		return outcome{}, true
	}
	// A return, or a jump to an enclosing statement.
	return o, true
}

func (in *Interpreter) executeForIn(n *ast.ForIn, f *frame) outcome {
	var result outcome

	// iterate executes the body once. A loop with one variable takes the
	// value called single, one with two variables takes the pair. It returns
	// false if the loop must end.
	iterate := func(single, first, second Value) bool {
		if len(n.Names) == 1 {
			f.declare(n.Names[0].Location, single)
		} else {
			f.declare(n.Names[0].Location, first)
			f.declare(n.Names[1].Location, second)
		}
		o, stop := in.executeBody(n.Body, n.Label, f)
		result = o
		return !stop
	}

	if r, isRange := n.Value.(*ast.Range); isRange {
		low, high := in.evaluateRange(r, f)
		for i := low; i <= high; i++ {
			// The second test prevents i from wrapping around, and the loop
			// from never ending, when high is the largest int.
			if !iterate(intValue(i), nilValue, nilValue) || i == high {
				break
			}
		}
		return result
	}

	value := in.evaluate(n.Value, f)
	if iterator, ok := in.callMetamethod(n.Value.Pos(), value, "__iter"); ok {
		value = iterator
	}
	switch value.kind() {
	case types.Array:
		// The length is read at each iteration, because the body may change it.
		array := value.asArray()
		for i := 0; i < len(array.elements); i++ {
			element := array.elements[i]
			if !iterate(element, intValue(int64(i)), element) {
				break
			}
		}
	case types.String:
		str := value.asString()
		for i := 0; i < len(str); {
			char := firstCharacter(str[i:])
			if !iterate(stringValue(char), intValue(int64(i)), stringValue(char)) {
				break
			}
			i += len(char)
		}
	case types.Map:
		m := value.asMap()
		for entry := m.first(); entry != nil; entry = m.after(entry) {
			if !iterate(entry.key, entry.key, entry.value) {
				break
			}
		}
	case types.Channel:
		if len(n.Names) == 2 {
			throw(n.Value.Pos(), types.TypeError, "a channel gives only one value for each iteration")
		}
		for {
			received, ok := in.receive(n.Value.Pos(), value.asChannel())
			if !ok || !iterate(received, nilValue, nilValue) {
				break
			}
		}
	case types.Iterator:
		in.iterate(n, value.asIterator(), func(values []Value) bool {
			return iterate(values[0], values[0], values[len(values)-1])
		})
	case types.Nil:
		throw(n.Value.Pos(), types.NilError, "cannot iterate over nil")
	default:
		throw(n.Value.Pos(), types.TypeError, "cannot iterate over %s", value.typeName())
	}
	return result
}
