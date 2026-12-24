// Package interp executes Loch programs by walking their syntax tree: each kind
// of statement and expression corresponds to a method that executes it, calling
// itself recursively for the nodes it contains.
//
// Programs must first be verified by the package checker, which also records in
// the syntax tree the types needed here. The interpreter does not trust it
// blindly, though: what comes from dynamic code can only be verified when it is
// executed.
package interp

import (
	"errors"
	"fmt"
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

	started  time.Time // when the interpreter was created
	output   io.Writer
	universe *scope // the predeclared names
	session  *scope // the module of the interactive session, if there is one
	created  int    // the number of functions created so far: see scope.lookup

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
}

// call is a call to a function written in Loch, or the import of a file.
type call struct {
	name string         // empty for imports
	pos  token.Position // of the call

	results  []*types.Type   // the types of the results of the function
	instance *types.Instance // of the function: see Function.instance
	iterator *Iterator       // if it is the body of an iterator function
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
	}
	in.universe = in.newUniverse()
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
	err := in.runModule(main, in.newModuleScope())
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
		in.session = in.newModuleScope()
	}
	return in.runModule(entry, in.session)
}

func (in *Interpreter) runModule(module *loader.Module, s *scope) error {
	in.current.calls, in.current.base = nil, 0
	return untilTermination(func() {
		thrown := in.attempt(func() { in.executeModule(module, s) })
		if thrown != nil {
			in.describe(thrown)
			panic(termination{thrown})
		}
	})
}

// declareAll declares the methods and functions of a module, which are visible
// everywhere in it, also before their declaration. It also prepares the scope
// for the variables: see scope.lookup.
func (in *Interpreter) declareAll(statements []ast.Stmt, module *scope) {
	for _, statement := range statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			in.declareFunction(n, module)
		case *ast.VarDecl:
			module.reserve(n)
		case *ast.VarGroup:
			for _, declaration := range n.Decls {
				module.reserve(declaration)
			}
		case *ast.MethodDecl:
			receiver := n.Static.Name
			if n.Static.Instance != nil {
				receiver = n.Static.Instance.Generic.Name
			}
			var method *Function
			if name := receiver + "." + n.Name; n.Function.Body == nil {
				method = in.libraryMethod(name, n)
			} else {
				method = in.newFunction(name, n.Function, module)
				method.receiverName = n.Receiver.Name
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
	kind   outcomeKind
	label  string  // for break and continue; may be empty
	values []Value // for return
}

type outcomeKind uint8

const (
	completed outcomeKind = iota
	broken                // break
	continued             // continue
	returned              // return
)

// refersTo reports whether a break or continue is directed to the statement
// with the given label.
func (o outcome) refersTo(label string) bool {
	return o.label == "" || o.label == label
}

func (in *Interpreter) execute(statement ast.Stmt, s *scope) outcome {
	switch n := statement.(type) {
	case *ast.VarDecl:
		in.declareVariables(n, s)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			in.declareVariables(declaration, s)
		}
	case *ast.FunctionDecl:
		// Those at the top level have already been declared by declareAll.
		if !s.isModule {
			in.declareFunction(n, s)
		}
	case *ast.ExprStmt:
		in.executeExpression(n, s)
	case *ast.Assignment:
		in.assign(n, s)
	case *ast.Update:
		target := in.place(n.Target, s)
		current := target.get()
		value := in.evaluate(n.Value, s)
		if n.IsStep && !current.isNumber() { // no metamethod can be used
			throwNotApplicable(n.Pos(), n.Operator, current, value)
		}
		target.set(in.binaryOperation(n.Pos(), n.Operator, current, value))
	case *ast.Block:
		return in.executeBlock(n, newScope(s))
	case *ast.If:
		return in.executeIf(n, s)
	case *ast.Switch:
		return in.executeSwitch(n, s)
	case *ast.TypeSwitch:
		return in.executeTypeSwitch(n, s)
	case *ast.Select:
		return in.executeSelect(n, s)
	case *ast.For:
		return in.executeFor(n, s)
	case *ast.ForIn:
		return in.executeForIn(n, s)
	case *ast.Break:
		return outcome{kind: broken, label: n.Label}
	case *ast.Continue:
		return outcome{kind: continued, label: n.Label}
	case *ast.Return:
		return outcome{kind: returned, values: in.returnValues(n, s)}
	case *ast.Yield:
		return in.yield(n, s)
	case *ast.Throw:
		value := in.evaluate(n.Value, s)
		if !hasType(value, types.ErrorType) {
			throw(n.Pos(), types.TypeError, "cannot throw %s: it is not an error", value.typeName())
		}
		throwValue(n.Pos(), value)
	case *ast.Try:
		return in.executeTry(n, s)
	case *ast.Defer:
		// The function and its arguments are evaluated now, but the call
		// happens when the block ends.
		function, arguments := in.prepareCall(n.Call, s)
		s.deferred = append(s.deferred, func() { in.invoke(n.Call.Pos(), function, arguments) })
	}
	return outcome{}
}

// returnValues evaluates the values of a return statement.
func (in *Interpreter) returnValues(n *ast.Return, s *scope) []Value {
	if len(n.Values) == 0 {
		return nil
	}
	results := in.current.calls[len(in.current.calls)-1].results
	values := in.evaluateExactly(len(results), n.Pos(), n.Values, s)
	for i, t := range results {
		if t != types.AnyType {
			values[i] = store(n.Values[min(i, len(n.Values)-1)].Pos(), values[i], t, "the result of the function")
		}
	}
	return values
}

// executeExpression executes an expression used as a statement, discarding its
// value. In the interactive session, the value is printed instead.
func (in *Interpreter) executeExpression(n *ast.ExprStmt, s *scope) {
	values := in.evaluateStatement(n.Expr, s)
	if s == in.session {
		for _, value := range values {
			fmt.Fprintln(in.output, in.toLiteral(n.Pos(), value))
		}
	}
}

// evaluateStatement evaluates an expression used as a statement. The functions that
// it calls can return any number of values.
func (in *Interpreter) evaluateStatement(expr ast.Expr, s *scope) []Value {
	switch n := expr.(type) {
	case *ast.Spawn:
		in.spawn(n, true, s)
		return nil
	case *ast.Call:
		return in.call(n, s)
	case *ast.OptionalChain:
		inner, ok := in.enterChain(n, s)
		if !ok {
			return []Value{nilValue}
		}
		return in.evaluateStatement(n.Rest, inner)
	}
	return []Value{in.evaluate(expr, s)}
}

// executeBlock executes the statements of a block in the given scope, which
// the caller has created for the block.
func (in *Interpreter) executeBlock(block *ast.Block, s *scope) outcome {
	return in.executeStatements(block.Statements, block.HasDefer, s)
}

func (in *Interpreter) executeStatements(statements []ast.Stmt, hasDefer bool, s *scope) outcome {
	if hasDefer {
		// The statements are executed by the recursive call, and the deferred
		// calls after it. Most blocks do not need this extra work.
		return in.withDeferred(s, func() outcome {
			return in.executeStatements(statements, false, s)
		})
	}
	for _, statement := range statements {
		if o := in.execute(statement, s); o.kind != completed {
			return o
		}
	}
	return outcome{}
}

// withDeferred executes the body of a block, then the calls deferred by it, the
// last one first. It does so also if the body throws an exception, which
// continues to propagate afterwards. An exception thrown by a deferred call
// replaces the previous one, and does not prevent the other calls.
func (in *Interpreter) withDeferred(s *scope, body func() outcome) outcome {
	var o outcome
	thrown := in.attempt(func() { o = body() })
	for len(s.deferred) > 0 {
		last := len(s.deferred) - 1
		deferred := s.deferred[last]
		s.deferred = s.deferred[:last]
		if err := in.attempt(deferred); err != nil {
			thrown = err
		}
	}
	if thrown != nil {
		panic(thrown)
	}
	return o
}

func (in *Interpreter) executeTry(n *ast.Try, s *scope) outcome {
	var o outcome
	thrown := in.attempt(func() { o = in.execute(n.Body, s) })
	if thrown == nil {
		return o
	}
	for _, clause := range n.Catches {
		t := in.actual(clause.Static)
		if !hasType(thrown.value, t) {
			continue
		}
		clauseScope := newScope(s)
		if clause.Name != "" {
			in.declare(clause.Name, t, thrown.value, clauseScope)
		}
		return in.execute(clause.Body, clauseScope)
	}
	panic(thrown)
}

func (in *Interpreter) declareVariables(n *ast.VarDecl, s *scope) {
	values := make([]Value, len(n.Names)) // nil, if there are no initial values
	if n.Values != nil {
		values = in.evaluateExactly(len(n.Names), n.Pos(), n.Values, s)
	}
	for i, name := range n.Names {
		// A short declaration may include variables that already exist, which
		// are simply assigned.
		if n.Short && s.variables[name.Name] != nil {
			assignVariable(name, s, values[i])
			continue
		}
		value, t := values[i], in.actual(n.Static[i])
		if n.Values != nil {
			value = store(name.Pos(), value, t, "the variable %s", name.Name)
		}
		in.declare(name.Name, t, value, s)
	}
}

func (in *Interpreter) declareFunction(n *ast.FunctionDecl, s *scope) {
	var function *Function
	if n.Function.Body == nil {
		function = &Function{name: n.Name, typ: n.Function.Static, native: in.libraryFunction(n.Pos(), n.Name)}
	} else {
		function = in.newFunction(n.Name, n.Function, s)
	}
	in.declare(n.Name, function.typ, functionValue(function), s)
	// The function must see its own name, which has just been declared.
	in.created++
	function.created = in.created
}

func (in *Interpreter) assign(n *ast.Assignment, s *scope) {
	// All the values are evaluated before any assignment, so that
	// "a, b = b, a" exchanges the variables.
	var targets []place
	for _, target := range n.Targets {
		targets = append(targets, in.place(target, s))
	}
	values := in.evaluateExactly(len(targets), n.Pos(), n.Values, s)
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

func (in *Interpreter) place(target ast.Expr, s *scope) place {
	switch n := target.(type) {
	case *ast.Selector:
		object := in.evaluate(n.Object, s)
		return place{
			get: func() Value { return in.member(n.Pos(), object, n.Name) },
			set: func(v Value) { in.setMember(n.Pos(), object, n.Name, v) },
		}
	case *ast.Index:
		object := in.evaluate(n.Object, s)
		key := in.evaluate(n.Key, s)
		return place{
			get: func() Value { return in.getIndex(n.Pos(), object, key) },
			set: func(v Value) { in.setIndex(n.Pos(), object, key, v) },
		}
	default:
		name := target.(*ast.Ident) // the parser accepts nothing else
		return place{
			get: func() Value { return in.evaluate(name, s) },
			set: func(v Value) { assignVariable(name, s, v) },
		}
	}
}

func assignVariable(name *ast.Ident, s *scope, value Value) {
	if name.Name == "_" {
		return
	}
	v := lookup(name, s)
	v.value = store(name.Pos(), value, v.typ, "the variable %s", name.Name)
}

// condition evaluates an expression that must be a bool.
func (in *Interpreter) condition(expr ast.Expr, s *scope) bool {
	value := in.evaluate(expr, s)
	if value.kind() != types.Bool {
		throw(expr.Pos(), types.TypeError, "a condition must be a bool, not %s", value.typeName())
	}
	return value.asBool()
}

func (in *Interpreter) executeIf(n *ast.If, s *scope) outcome {
	s = newScope(s) // for the variables declared by Init
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	switch {
	case in.condition(n.Condition, s):
		return in.execute(n.Then, s)
	case n.Else != nil:
		return in.execute(n.Else, s)
	}
	return outcome{}
}

func (in *Interpreter) executeSwitch(n *ast.Switch, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	var value Value
	if n.Value != nil {
		value = in.evaluate(n.Value, s)
	}

	// The default clause can be anywhere, but it is considered last.
	var chosen *ast.Case
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if in.matches(n, clause, value, s) {
			chosen = clause
			break
		}
	}
	if chosen == nil {
		return outcome{}
	}

	return in.executeClause(chosen.Body, n.Label, s)
}

// executeClause executes the chosen clause of a switch with the given label.
func (in *Interpreter) executeClause(body *ast.Block, label string, s *scope) outcome {
	o := in.execute(body, s)
	if o.kind == broken && o.refersTo(label) {
		return outcome{}
	}
	return o
}

func (in *Interpreter) executeTypeSwitch(n *ast.TypeSwitch, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	value := in.evaluate(n.Value, s)

	var chosen *ast.TypeCase
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if in.matchesType(clause, value) {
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
	if n.Name != "" {
		in.declare(n.Name, in.actual(chosen.Variable), value, s)
	}
	return in.executeClause(chosen.Body, n.Label, s)
}

func (in *Interpreter) matchesType(clause *ast.TypeCase, value Value) bool {
	return slices.ContainsFunc(clause.Static, func(t *types.Type) bool { return hasType(value, in.actual(t)) })
}

// matches reports whether one of the items of a clause matches the value.
func (in *Interpreter) matches(n *ast.Switch, clause *ast.Case, value Value, s *scope) bool {
	for _, item := range clause.Items {
		var matched bool
		if r, isRange := item.(*ast.Range); isRange {
			low, high := in.evaluateRange(r, s)
			matched = inRange(value, low, high)
		} else if n.Value == nil {
			matched = in.condition(item, s)
		} else {
			matched = in.equal(item.Pos(), value, in.evaluate(item, s))
		}
		if matched {
			return true
		}
	}
	return false
}

func (in *Interpreter) executeFor(n *ast.For, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	for n.Condition == nil || in.condition(n.Condition, s) {
		if o, stop := in.executeBody(n.Body, n.Label, s); stop {
			return o
		}
		// Each iteration has its own variables, so that the closures created
		// by the body keep the values of their iteration. The next iteration
		// starts from a copy of the current values.
		s = s.copy()
		if n.Post != nil {
			in.execute(n.Post, s)
		}
	}
	return outcome{}
}

// executeBody executes an iteration of the loop with the given label. If stop
// is true the loop must end, with the returned outcome.
func (in *Interpreter) executeBody(body *ast.Block, label string, s *scope) (o outcome, stop bool) {
	o = in.execute(body, s)
	switch {
	case o.kind == completed, o.kind == continued && o.refersTo(label):
		return outcome{}, false
	case o.kind == broken && o.refersTo(label):
		return outcome{}, true
	}
	// A return, or a jump to an enclosing statement.
	return o, true
}

func (in *Interpreter) executeForIn(n *ast.ForIn, s *scope) outcome {
	var result outcome
	var declared []*types.Type
	for _, t := range n.Static {
		declared = append(declared, in.actual(t))
	}

	// iterate executes the body once. A loop with one variable takes the
	// value called single, one with two variables takes the pair. It returns
	// false if the loop must end.
	iterate := func(single, first, second Value) bool {
		iteration := newScope(s) // new variables for each iteration
		if len(n.Names) == 1 {
			in.declare(n.Names[0].Name, declared[0], single, iteration)
		} else {
			in.declare(n.Names[0].Name, declared[0], first, iteration)
			in.declare(n.Names[1].Name, declared[1], second, iteration)
		}
		o, stop := in.executeBody(n.Body, n.Label, iteration)
		result = o
		return !stop
	}

	if r, isRange := n.Value.(*ast.Range); isRange {
		low, high := in.evaluateRange(r, s)
		for i := low; i <= high; i++ {
			// The second test prevents i from wrapping around, and the loop
			// from never ending, when high is the largest int.
			if !iterate(intValue(i), nilValue, nilValue) || i == high {
				break
			}
		}
		return result
	}

	value := in.evaluate(n.Value, s)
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
