// Package checker verifies a program before its execution. It computes the
// static type of every expression, and reports the operations that cannot be
// valid for the types involved (SPEC.md, "The typing model").
//
// An expression whose type is not known has type any, and nearly everything is
// allowed on it: the interpreter will verify it when the program runs.
//
// The types that the interpreter needs are recorded in the syntax tree, in the
// fields called Static: a program must be checked before it is executed.
//
// The checker also follows the paths that the execution can take, to know which
// variables have a value and which ones are not nil at each point: see flow.
package checker

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Checker checks the modules of a program. All the mistakes are collected, so
// that they can be reported together.
type Checker struct {
	// Strict enables strict mode, which reports the use of the type any where
	// it is not written explicitly.
	Strict bool

	universe *scope // the predeclared names
	modules  map[*loader.Module]*module
	session  *module // the module of the interactive session, if there is one
	errors   []*token.Error

	// The fields that follow are about the module being checked.

	module *module
	// order counts the declarations and the functions met so far. By comparing
	// two of these numbers we know which one comes first.
	order int
	// delayed contains the checks to be done after all the statements at the
	// top level, when the types of all the module variables are known.
	delayed []func()
	// definitions contains the declared types whose definition has not been
	// examined yet: see complete.
	definitions map[*types.Type]definition
	// assignments contains what is known about the variables of the module, by
	// the position of their declaration.
	assignments map[token.Position]*assignments
	flow        flow
	targets     []*jumpTarget // the enclosing loops and switch statements
}

// module is the result of checking a module.
type module struct {
	scope   *scope
	exports map[string]*symbol
	// declared contains the types declared at the top level of the module: only
	// these can have methods.
	declared map[*types.Type]bool
}

func New() *Checker {
	return &Checker{
		universe:    newUniverse(),
		modules:     make(map[*loader.Module]*module),
		definitions: make(map[*types.Type]definition),
	}
}

// Check checks a program, starting from its main module, and returns the
// mistakes found, in the order in which they appear in each module.
func (c *Checker) Check(main *loader.Module) []*token.Error {
	c.errors = nil
	c.checkFile(main)
	return c.errors
}

// inSession reports whether the code being checked belongs to the interactive
// session. There, a later entry can declare a name again with another type, while
// the functions already declared continue to use it. What the checker finds out
// about a name is then not certain, and must not be recorded for the direct
// operations of the interpreter: the general ones examine the actual values, and
// throw an exception if they are of the wrong type.
func (c *Checker) inSession() bool {
	return c.module.scope.redeclarable
}

// certain returns a type to be recorded in the syntax tree for the direct
// operations, or nil if they cannot rely on it: see inSession.
func (c *Checker) certain(t *types.Type) *types.Type {
	if c.inSession() {
		return nil
	}
	return t
}

// CheckEntry checks an entry of the interactive session. All the entries belong
// to the same module, but those with mistakes leave no trace in it, because
// they are not executed.
func (c *Checker) CheckEntry(entry *loader.Module) []*token.Error {
	c.errors = nil
	if c.session == nil {
		c.session = c.newModule()
		c.session.scope.redeclarable = true
	}
	attempt := c.session.copy()
	restoreMethods := saveMethods(c.session.declared)
	modules := maps.Clone(c.modules)
	c.checkModule(entry, attempt)
	if len(c.errors) > 0 {
		restoreMethods()
		c.modules = modules
	} else {
		c.session = attempt
	}
	return c.errors
}

// saveMethods returns a function that removes the methods added to some types
// from now on.
func saveMethods(declared map[*types.Type]bool) (restore func()) {
	saved := make(map[*types.Type]map[string]*types.Type)
	for t := range declared {
		saved[t] = maps.Clone(t.Methods)
	}
	return func() {
		for t, methods := range saved {
			t.Methods = methods
		}
	}
}

// copy returns a copy of a module to which other names can be added.
func (m *module) copy() *module {
	return &module{scope: m.scope.copy(), declared: maps.Clone(m.declared)}
}

func (c *Checker) newModule() *module {
	s := newScope(c.universe)
	s.isModule = true
	return &module{scope: s, declared: make(map[*types.Type]bool)}
}

// checkFile returns the module defined by a file, checking it if this is the
// first time that it is needed.
func (c *Checker) checkFile(source *loader.Module) *module {
	m, ok := c.modules[source]
	if !ok {
		m = c.newModule()
		c.checkModule(source, m)
		c.modules[source] = m
	}
	return m
}

func (c *Checker) checkModule(source *loader.Module, m *module) {
	// The imported modules come first, one at a time, so that the state of the
	// checker is always about a single module.
	for _, spec := range source.File.Imports {
		if imported := source.Imports[spec.Path]; imported != nil {
			c.checkFile(imported)
		}
	}

	// The module is examined twice. When the statements that follow the
	// declaration of a variable are examined for the first time, the functions
	// they contain have not been considered yet, and we do not know whether
	// they assign the variable. The first time is only used to find it out.
	c.assignments = make(map[token.Position]*assignments)
	firstError := len(c.errors)
	restoreMethods := saveMethods(m.declared)
	c.examine(source, m.copy())
	c.errors = c.errors[:firstError]
	restoreMethods()
	c.examine(source, m)

	m.exports = make(map[string]*symbol)
	for _, name := range source.File.ExportedNames() {
		if sym, ok := m.scope.symbols[name]; ok { // false for the blank identifier
			m.exports[name] = sym
		}
	}

	// Because of the delayed checks, the mistakes are not in order. The same
	// one may also have been found twice.
	found := c.errors[firstError:]
	slices.SortStableFunc(found, func(a, b *token.Error) int {
		return cmp.Or(cmp.Compare(a.Pos.Line, b.Pos.Line), cmp.Compare(a.Pos.Column, b.Pos.Column))
	})
	found = slices.CompactFunc(found, func(a, b *token.Error) bool { return *a == *b })
	c.errors = c.errors[:firstError+len(found)]
}

// examine checks the content of a module, whose imports have already been
// checked.
func (c *Checker) examine(source *loader.Module, m *module) {
	c.module = m
	c.flow = flow{}
	c.targets = nil
	own := source.File.OwnNames()
	for _, spec := range source.File.Imports {
		c.importModule(spec, source.Imports[spec.Path], own)
	}
	c.declareAll(source.File.Statements)
	c.statements(source.File.Statements, m.scope)

	// A delayed check can add others: a function may contain other functions.
	for len(c.delayed) > 0 {
		check := c.delayed[0]
		c.delayed = c.delayed[1:]
		check()
	}
}

// importModule declares what is imported by the current module. The source is
// nil for the modules of the standard library that are not written in Loch. With
// "import .", the names that the current module gives to something else are not
// imported.
func (c *Checker) importModule(spec *ast.Import, source *loader.Module, own []string) {
	var imported *module
	if source == nil {
		imported = standardModules[spec.Path]
		if imported == nil {
			c.fail(spec.Pos(), "there is no module %q", spec.Path)
			// Any name could come from the missing module: declaring it as a
			// dynamic value avoids an error for each of its uses.
			if spec.Name != "." {
				c.declare(spec.Pos(), spec.Name, &symbol{kind: constantSymbol, typ: types.AnyType}, c.module.scope)
			}
			return
		}
	} else {
		imported = c.checkFile(source)
	}

	if spec.Name != "." {
		c.declare(spec.Pos(), spec.Name, &symbol{kind: moduleSymbol, module: imported, path: spec.Path}, c.module.scope)
		return
	}
	// The order is not important, except to always report the same errors.
	for _, name := range slices.Sorted(maps.Keys(imported.exports)) {
		if slices.Contains(own, name) {
			continue
		}
		scope := c.module.scope
		if scope.symbols[name] != nil && !scope.redeclarable {
			c.fail(spec.Pos(), "%s is also exported by another module imported with a period", name)
			continue
		}
		sym := *imported.exports[name]
		sym.imported = true
		c.declare(spec.Pos(), name, &sym, scope)
	}
}

// fail records a mistake. The analysis continues: whoever finds a mistake in an
// expression gives it the type any, so that it does not cause other errors.
func (c *Checker) fail(pos token.Position, format string, args ...any) {
	c.errors = append(c.errors, &token.Error{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

// implicitAny reports a type any that is not written in the program, if the
// checker is in strict mode.
func (c *Checker) implicitAny(pos token.Position, format string, args ...any) {
	if c.Strict {
		c.fail(pos, "strict mode: "+format, args...)
	}
}

// later schedules a check for when all the top level has been examined.
func (c *Checker) later(check func()) {
	c.delayed = append(c.delayed, check)
}
