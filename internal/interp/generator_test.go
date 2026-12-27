package interp

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// generator writes random programs that the package jit can compile, at least in part:
// see TestGeneratedPrograms. They are valid, and always end.
//
// The functions work on numbers and on the types below. Each one can call the previous
// ones, and is then called with random values. What they compute has no meaning, but they
// use everything that the generated code can do, combined in ways that nobody would
// write, and often in the presence of errors, such as an index out of range.
type generator struct {
	*rand.Rand
	lines     []string
	functions []generatedFunction // those that can be called
	names     int                 // how many have been used

	// The habits of this program, which are probabilities. If all the programs were
	// similar, some combinations would be too rare.
	calling, creating, writing float64

	// For the function being written:
	variables   []generatedVariable // those that can be used at this point
	self        *generatedFunction  // nil if it is not recursive
	loops       int                 // around the current statement
	interpreted bool                // it cannot be compiled, but its loops can
	// times is how many times a call can execute the current statement, more or less,
	// and cost is how many statements it can execute.
	times, cost int
}

type generatedVariable struct {
	name, typ string
	constant  bool // it cannot be assigned
}

type generatedFunction struct {
	name        string
	parameters  []string // their types; the first one is the receiver of a method
	result      string   // empty if there is none
	isMethod    bool
	isRecursive bool // it has another parameter, the last one, that limits the depth
	cost        int
}

// maxCost limits the duration of a function: see generator.cost.
const maxCost = 20_000

const generatedTypes = `import "std/math"

type Unused struct {}
type Small struct {
  i int
  f float
  b bool
}
type Big struct {
  name ?string
  Small
  n int
  s Small
  ints []int
  floats []float
  small ?Small
  big ?Big
  maybe ?[]int
}
println(math.sqrt(4))
`

// generatedFields contains, for each type, the fields of Small and Big that have it.
var generatedFields = map[string][][2]string{
	"int":     {{"Small", "i"}, {"Big", "i"}, {"Big", "n"}, {"Big", "Small.i"}, {"Big", "s.i"}},
	"float":   {{"Small", "f"}, {"Big", "f"}, {"Big", "s.f"}},
	"bool":    {{"Small", "b"}, {"Big", "b"}},
	"[]int":   {{"Big", "ints"}},
	"[]float": {{"Big", "floats"}},
	"Small":   {{"Big", "s"}, {"Big", "Small"}},
	"?Small":  {{"Big", "small"}},
	"?Big":    {{"Big", "big"}},
	"?[]int":  {{"Big", "maybe"}},
}

// generatedChains contains what can follow x?. for a variable of type Big.
var generatedChains = map[string][]string{
	"int":    {"i", "n", "s.i", "small?.i", "big?.small?.i", "maybe?.length", "maybe?.[1]", "ints[0]"},
	"float":  {"f", "s.f", "big?.f", "big?.small?.f"},
	"bool":   {"b", "small?.b"},
	"?Small": {"small", "s", "Small", "big?.small"},
	"?Big":   {"big", "big?.big"},
	"?[]int": {"maybe", "ints", "big?.ints"},
}

var generatedObjects = []string{"[]int", "[]float", "[]bool", "[][]int", "[][]float", "[]Small", "[]Big", "Small", "Big", "?Small", "?Big", "?[]int"}

func generate(seed uint64) string {
	g := &generator{Rand: rand.New(rand.NewPCG(seed, 0))}
	g.calling = oneOf(g, 0.05, 0.1, 0.3)
	g.creating = oneOf(g, 0, 0.1, 0.35)
	g.writing = oneOf(g, 0, 0.3, 0.5)
	g.lines = append(g.lines, generatedTypes)
	for range 6 {
		g.function()
	}
	g.main()
	return strings.Join(g.lines, "\n") + "\n"
}

func oneOf[T any](g *generator, list ...T) T { return list[g.IntN(len(list))] }

func (g *generator) chance(p float64) bool { return g.Float64() < p }

func (g *generator) newName(prefix string) string {
	g.names++
	return fmt.Sprint(prefix, g.names)
}

func (g *generator) write(format string, arguments ...any) {
	g.lines = append(g.lines, fmt.Sprintf(format, arguments...))
	g.cost += g.times
}

func isOptional(t string) bool { return t[0] == '?' }
func isNumber(t string) bool   { return t == "int" || t == "float" }

// Functions.

func (g *generator) function() {
	f := generatedFunction{name: g.newName("f"), isMethod: g.chance(0.35), isRecursive: g.chance(0.25)}
	if f.isMethod {
		f.parameters = append(f.parameters, oneOf(g, "Small", "Big"))
	} else if g.chance(0.6) {
		f.parameters = append(f.parameters, "Big") // a source of objects of many types
	}
	for range 1 + g.IntN(3) {
		f.parameters = append(f.parameters, oneOf(g, append([]string{"int", "float", "int", "float", "Big", "?Big"}, generatedObjects...)...))
	}
	f.result = oneOf(g, "int", "float", "int", "float", "", "", "Big", oneOf(g, generatedObjects...))

	g.variables, g.times, g.cost = nil, 1, 0
	var list []string
	for i, t := range f.parameters {
		name := fmt.Sprint("p", i)
		g.variables = append(g.variables, generatedVariable{name: name, typ: t})
		list = append(list, name+" "+t)
	}
	g.self = nil
	if f.isRecursive {
		g.self = &f
		list = append(list, "depth int")
	}
	header := "fn "
	if f.isMethod {
		header, list = "fn ("+list[0]+") ", list[1:]
	}
	g.write("%s%s(%s) %s {", header, f.name, strings.Join(list, ", "), f.result)
	if g.interpreted = g.chance(0.15); g.interpreted {
		// The function cannot be compiled, because it uses a string. Its loops can.
		g.write(`var text = "x"`)
		g.write(`if text == "" { return %s }`, g.returned(f.result))
	}
	g.write("var a int = %s", g.integer(2))
	g.write("var b float = %s", g.number("float", 2))
	g.variables = append(g.variables, generatedVariable{name: "a", typ: "int"}, generatedVariable{name: "b", typ: "float"})
	g.block(2, f.result)
	g.write("return %s", g.returned(f.result))
	g.write("}\n")

	if f.isRecursive {
		g.cost *= 16 // a function calls itself at most twice, and the depth is at most 3
	}
	f.cost = g.cost
	g.functions = append(g.functions, f)
}

func (g *generator) returned(t string) string {
	switch {
	case t == "":
		return ""
	case t == "?Big" && g.has("Big") && g.chance(g.creating):
		t = "Big"
	}
	if t == "Big" && g.has(t) && g.chance(g.creating) {
		return g.create(t, 2) // only what a function returns can be seen by the interpreter
	}
	return g.expression(t, 2)
}

// call returns a call to a function that has a result of the given type, or that has
// none if it is empty. The result is empty if there are no such functions, or if they
// would take too long.
func (g *generator) call(result string, depth int) string {
	var list []generatedFunction
	for _, f := range g.functions {
		isPossible := !slices.ContainsFunc(f.parameters, func(t string) bool { return !g.has(t) })
		if f.result == result && isPossible && g.cost+g.times*f.cost < maxCost {
			list = append(list, f)
		}
	}
	if len(list) == 0 {
		return ""
	}
	f := oneOf(g, list...)
	g.cost += g.times * f.cost
	return g.callOf(f, fmt.Sprint(g.IntN(4)), func(t string) string { return g.expression(t, depth-1) })
}

func (g *generator) callOf(f generatedFunction, limit string, argument func(t string) string) string {
	var arguments []string
	for i, t := range f.parameters {
		if i == 0 && f.isMethod && t == "Small" && g.chance(0.3) {
			t = "Big" // the method is promoted
		}
		arguments = append(arguments, argument(t))
	}
	if f.isRecursive {
		arguments = append(arguments, limit)
	}
	if f.isMethod {
		return fmt.Sprintf("%s.%s(%s)", arguments[0], f.name, strings.Join(arguments[1:], ", "))
	}
	return fmt.Sprintf("%s(%s)", f.name, strings.Join(arguments, ", "))
}

// main calls each function with some values. After each call, it prints all the objects,
// which the function can have modified.
func (g *generator) main() {
	g.variables, g.self, g.times, g.creating = nil, nil, 1, 0
	var names []string
	for _, t := range generatedObjects {
		for range 2 {
			name := g.newName("g")
			g.write("var %s %s = %s", name, t, g.literal(t, 2))
			g.variables = append(g.variables, generatedVariable{name: name, typ: t})
			names = append(names, name)
		}
	}
	argument := func(t string) string {
		if list := g.having(t, false); len(list) > 0 {
			return oneOf(g, list...).name
		}
		return g.literal(t, 0)
	}
	for _, f := range g.functions {
		for range 5 {
			call := g.callOf(f, fmt.Sprint(g.IntN(4)), argument)
			if f.result != "" {
				call = "println(" + call + ")"
			}
			g.write("try { %s } catch e { println(e.message()) }", call)
			g.write("println(%s)", strings.Join(names, ", "))
		}
	}
	// An error that is not caught shows the calls.
	for _, f := range slices.Backward(g.functions) {
		g.write("%s", g.callOf(f, "3", argument))
	}
}

// literal returns a value that does not depend on the variables.
func (g *generator) literal(t string, depth int) string {
	switch {
	case t == "int":
		return oneOf(g, "0", "1", "2", "3", "7", "10", "100", "4095", "4096", "65536", "1000003", "9223372036854775807", "(-1)", "(-5)",
			fmt.Sprint(g.Int64N(1<<62)))
	case t == "float":
		return oneOf(g, "0.0", "0.1", "0.5", "1.0", "(-1.5)", "31.0", "1e18", "1e300", "5e-324", "9223372036854775807.0",
			"math.sqrt(-1.0)", "(1e300 * 1e300)", "(-1e300 * 1e300)", fmt.Sprintf("(%f)", g.Float64()*2000-1000))
	case t == "bool":
		return oneOf(g, "true", "false")
	case isOptional(t):
		if depth <= 0 || g.chance(0.35) {
			return "nil"
		}
		return g.literal(t[1:], depth-1)
	case t == "Small":
		return fmt.Sprintf("(Small{i: %s, f: %s, b: %s})", g.literal("int", 0), g.literal("float", 0), g.literal("bool", 0))
	case t == "Big":
		return fmt.Sprintf("(Big{name: \"x\", Small: %s, n: %s, s: %s, ints: %s, floats: %s, small: %s, big: %s, maybe: %s})",
			g.literal("Small", 0), g.literal("int", 0), g.literal("Small", 0), g.literal("[]int", 0), g.literal("[]float", 0),
			g.literal("?Small", depth), g.literal("?Big", depth), g.literal("?[]int", depth))
	}
	var elements []string
	for range 1 + g.IntN(6) {
		elements = append(elements, g.literal(t[2:], depth-1))
	}
	return "[" + strings.Join(elements, ", ") + "]"
}

// Statements.

func (g *generator) block(depth int, result string) {
	variables := len(g.variables)
	for range 1 + g.IntN(3) {
		g.statement(depth, result)
	}
	g.variables = g.variables[:variables]
}

// nested writes a block that is executed the given number of times, with other variables.
func (g *generator) nested(times, depth int, result string, variables ...generatedVariable) {
	outer, before := g.times, len(g.variables)
	g.times *= times
	g.variables = append(g.variables, variables...)
	g.block(depth-1, result)
	g.variables, g.times = g.variables[:before], outer
}

// having returns the variables of a type.
func (g *generator) having(t string, toAssign bool) (list []generatedVariable) {
	for _, v := range g.variables {
		if v.typ == t && !(toAssign && v.constant) {
			list = append(list, v)
		}
	}
	return list
}

// has reports whether there is a value of a type, without writing a literal: the generated
// code cannot create arrays, so a function with one in it would not be compiled.
func (g *generator) has(t string) bool {
	switch {
	case !strings.HasPrefix(t, "["):
		return t != "Big" || len(g.having(t, false)) > 0 || g.creating > 0 && g.has("[]int") && g.has("[]float")
	case len(g.having(t, false)) > 0, len(g.having("[]"+t, false)) > 0:
		return true
	}
	return generatedFields[t] != nil && len(g.having("Big", false)) > 0
}

// oneAvailable returns one of the types for which there is a value, or an empty string.
func (g *generator) oneAvailable(types ...string) string {
	types = slices.DeleteFunc(types, func(t string) bool { return !g.has(t) })
	if len(types) == 0 {
		return ""
	}
	return oneOf(g, types...)
}

func (g *generator) statement(depth int, result string) {
	switch {
	case g.chance(g.writing) && g.assignPlace():
		return
	case g.chance(g.calling):
		if call := g.call(oneOf(g, "", "", "int", "float"), 2); call != "" {
			g.write("%s", call)
			return
		}
	case g.interpreted && g.loops == 0 && depth > 0 && g.chance(0.5):
		g.write("try {") // the variables can be seen after an error
		g.nested(1, depth, result)
		g.write("} catch e { println(e.message(), a, b) }")
		return
	case g.self != nil && g.times == 1 && g.chance(0.3):
		g.recursiveCall()
		return
	}
	isInLoop := g.loops > 0
	switch k := g.IntN(20); {
	case k < 4:
		g.assignVariables()
	case k < 6:
		g.declare()
	case k < 9 && depth > 0:
		g.write("if %s {", g.condition(2))
		g.nested(1, depth, result)
		g.write("} else {")
		g.nested(1, depth, result)
		g.write("}")
	case k < 11 && depth > 0:
		g.notNil(depth, result)
	case k < 14 && depth > 0 && g.loops < 2:
		g.loopOnNumbers(depth, result)
	case k < 17 && depth > 0 && g.loops < 2:
		g.loopOnArray(depth, result)
	case k < 18 && isInLoop:
		g.write("if %s { %s }", g.condition(1), oneOf(g, "break", "continue"))
	case k < 19 && depth < 2:
		g.write("if %s { return %s }", g.condition(1), g.returned(result))
	default:
		g.assignVariables()
	}
}

// recursiveCall writes a call of the function to itself. There are at most two of them:
// see function.
func (g *generator) recursiveCall() {
	f := *g.self
	call := g.callOf(f, "depth - 1", func(t string) string { return g.expression(t, 0) })
	if variables := g.having(f.result, true); len(variables) > 0 {
		call = oneOf(g, variables...).name + " = " + call
	}
	g.write("if depth > 0 { %s }", call)
	if g.chance(0.5) {
		g.self = nil
	}
}

func (g *generator) assignVariables() {
	var list []generatedVariable
	for _, v := range g.variables {
		if !v.constant {
			list = append(list, v)
		}
	}
	x, y := oneOf(g, list...), oneOf(g, list...)
	switch {
	case x != y && g.chance(0.3):
		g.write("%s, %s = %s, %s", x.name, y.name, g.expression(x.typ, 2), g.expression(y.typ, 2))
	case isNumber(x.typ) && g.chance(0.5):
		g.write("%s %s %s", x.name, oneOf(g, "+=", "-=", "*="), g.expression(x.typ, 2))
	default:
		g.write("%s = %s", x.name, g.expression(x.typ, 3))
	}
}

func (g *generator) declare() {
	t := g.oneAvailable(append([]string{"int", "float", "bool", "Small", "Big"}, generatedObjects...)...)
	name := g.newName("v")
	g.write("var %s %s = %s", name, t, g.expression(t, 2))
	g.use(name, t)
	g.variables = append(g.variables, generatedVariable{name: name, typ: t})
}

// use writes a statement that uses a variable, which is required.
func (g *generator) use(name, t string) {
	switch {
	case isOptional(t):
		g.write("if %s == nil { }", name)
	case strings.HasPrefix(t, "[]"):
		g.write("if %s.length == 0 { }", name)
	case t == "Small" || t == "Big":
		g.write("if %s.i == 0 { }", name)
	default:
		g.write("if %s == %s { }", name, name)
	}
}

// notNil uses an optional variable where it is not nil.
func (g *generator) notNil(depth int, result string) {
	var list []generatedVariable
	for _, v := range g.variables {
		if isOptional(v.typ) {
			list = append(list, v)
		}
	}
	if len(list) == 0 {
		g.assignVariables()
		return
	}
	v := oneOf(g, list...)
	g.write("if %s != nil {", v.name)
	// The type changes in the block, unless the variable is assigned.
	outer := g.variables
	g.variables = slices.DeleteFunc(slices.Clone(outer), func(w generatedVariable) bool { return w == v })
	g.nested(1, depth, result, generatedVariable{v.name, v.typ[1:], true})
	g.variables = outer
	g.write("}")
}

func (g *generator) loopOnNumbers(depth int, result string) {
	name, count := g.newName("i"), g.IntN(10)
	variable := generatedVariable{name, "int", true}
	switch g.IntN(4) {
	case 0:
		g.write("for %s in 0..<%d {", name, count)
	case 1:
		g.write("for %s in %d..%d {", name, g.IntN(7)-3, count-3)
	case 2:
		g.write("for %s := 0; %s < %d; %s++ {", name, name, count, name)
	case 3:
		variable.typ = "float"
		g.write("for %s := 0.5; %s < %d; %s++ {", name, name, count, name)
	}
	g.loops++
	g.nested(count+1, depth, result, variable)
	g.loops--
	g.write("}")
}

func (g *generator) loopOnArray(depth int, result string) {
	t := g.oneAvailable("[]int", "[]float", "[]bool", "[]Small", "[]Big", "[][]int", "[][]float")
	if t == "" {
		g.assignVariables()
		return
	}
	element := generatedVariable{name: g.newName("x"), typ: t[2:]}
	variables, names := []generatedVariable{element}, element.name
	array := g.expression(t, 1)
	if g.chance(0.5) {
		index := generatedVariable{g.newName("k"), "int", true}
		variables, names = append(variables, index), index.name+", "+names
	}
	g.write("for %s in %s {", names, array)
	g.use(element.name, element.typ)
	g.loops++
	g.nested(10, depth, result, variables...)
	g.loops--
	g.write("}")
}

// place returns an element or a field that contains a number or a bool, and its type.
func (g *generator) place() (place, t string) {
	t = oneOf(g, "int", "float", "int", "float", "bool")
	if g.has("[]"+t) && g.chance(0.5) {
		return g.element(t, 1), t
	}
	return g.field(t, 1), t
}

// assignPlace assigns an element or a field, or adds an element to an array. It returns
// false if there are no objects.
func (g *generator) assignPlace() bool {
	array := g.oneAvailable("[]int", "[]float", "[]bool")
	if array == "" {
		return false
	}
	place, t := g.place()
	switch k := g.IntN(10); {
	case k < 2:
		// The limit is necessary because a loop also visits the elements that it adds.
		xs := g.object(array, 1)
		g.write("if %s.length < %d { %s.push(%s) }", xs, 6+g.IntN(10), xs, g.expression(array[2:], 2))
	case k < 4 || t == "bool":
		g.write("%s = %s", place, g.expression(t, 2))
	case k < 7:
		operator := oneOf(g, "+=", "-=", "*=", "/=")
		if t == "int" {
			operator = oneOf(g, "+=", "-=", "*=", "/=", "%=", "&=", "|=")
		}
		g.write("%s %s %s", place, operator, g.number(t, 2))
	case k < 8:
		g.write("%s%s", place, oneOf(g, "++", "--"))
	default:
		other, u := g.place()
		if variables := g.having("int", true); len(variables) > 0 && g.chance(0.4) {
			other, u = oneOf(g, variables...).name, "int"
		}
		g.write("%s, %s = %s, %s", other, place, g.expression(u, 1), g.expression(t, 1))
	}
	return true
}

// Expressions. The depth limits their size.

func (g *generator) expression(t string, depth int) string {
	switch t {
	case "int":
		return g.integer(depth)
	case "float":
		return g.number(t, depth)
	case "bool":
		return g.condition(depth)
	}
	return g.object(t, depth)
}

// anywhere returns an expression of any type, with one of the forms that all of them
// have in common. The result is empty if none of them has been chosen.
func (g *generator) anywhere(t string, depth int) string {
	if depth <= 0 {
		return ""
	}
	switch k := g.Float64(); {
	case k < g.calling:
		return g.call(t, depth-1)
	case k < g.calling+0.06:
		return fmt.Sprintf("(if %s { %s } else { %s })", g.condition(depth-1), g.expression(t, depth-1), g.expression(t, depth-1))
	case k < g.calling+0.14:
		// x?.rest, with a value for when x is nil.
		if arrays := g.having("?[]int", false); len(arrays) > 0 && t == "int" && g.chance(0.5) {
			return fmt.Sprintf("(%s?.[%s] ?? %s)", oneOf(g, arrays...).name, g.index(depth-1), g.expression(t, depth-1))
		}
		if variables := g.having("?Big", false); len(variables) > 0 && !isOptional(t) && generatedChains[t] != nil {
			rest := oneOf(g, generatedChains[t]...)
			if array := "[]" + t; generatedFields[array] != nil && g.chance(0.4) {
				rest = fmt.Sprintf("%s[%s]", generatedFields[array][0][1], g.index(depth-1))
			}
			return fmt.Sprintf("(%s?.%s ?? %s)", oneOf(g, variables...).name, rest, g.expression(t, depth-1))
		}
	case k < g.calling+0.3 && g.hasField(t):
		return g.field(t, depth-1)
	case k < g.calling+0.42 && g.has("[]"+t):
		return g.element(t, depth-1)
	}
	return ""
}

// hasField reports whether there is a struct with a field of a type.
func (g *generator) hasField(t string) bool {
	return slices.ContainsFunc(generatedFields[t], func(field [2]string) bool { return g.has(field[0]) })
}

func (g *generator) field(t string, depth int) string {
	field := oneOf(g, generatedFields[t]...)
	for !g.has(field[0]) {
		field = oneOf(g, generatedFields[t]...)
	}
	return g.object(field[0], depth) + "." + field[1]
}

func (g *generator) element(t string, depth int) string {
	return fmt.Sprintf("%s[%s]", g.object("[]"+t, depth), g.index(depth))
}

// index returns an int that is not often out of range.
func (g *generator) index(depth int) string {
	variables := g.having("int", false)
	switch k := g.IntN(20); {
	case k < 7 && len(variables) > 0:
		return fmt.Sprintf("%s & %d", oneOf(g, variables...).name, oneOf(g, 1, 1, 3))
	case k < 10 && len(variables) > 0:
		return oneOf(g, variables...).name
	case k < 13:
		if call := g.call("int", depth); call != "" {
			return call + " & 1"
		}
	case k == 13:
		return g.integer(depth)
	}
	return fmt.Sprint(g.IntN(3))
}

// variableOr returns a variable of type t, if there is one, or a literal.
func (g *generator) variableOr(t string, p float64) string {
	if variables := g.having(t, false); len(variables) > 0 && g.chance(p) {
		return oneOf(g, variables...).name
	}
	return g.literal(t, 0)
}

func (g *generator) integer(depth int) string {
	if e := g.anywhere("int", depth); e != "" {
		return e
	}
	switch k := g.IntN(10); {
	case depth <= 0 || k < 3:
		return g.variableOr("int", 0.7)
	case k == 3:
		return "(-" + g.integer(depth-1) + ")"
	case k == 4:
		return fmt.Sprintf("(%s %s %d)", g.integer(depth-1), oneOf(g, "<<", ">>"), g.IntN(64))
	case k == 5:
		return "int(" + g.number("float", depth-1) + ")"
	case k == 6 && g.has("[]int"):
		return g.object("[]int", depth-1) + ".length"
	}
	operator := oneOf(g, "+", "-", "*", "+", "-", "*", "/", "%", "&", "|", "^")
	return fmt.Sprintf("(%s %s %s)", g.integer(depth-1), operator, g.integer(depth-1))
}

// number returns an expression that can be used where the type int or float is
// required: an int is converted.
func (g *generator) number(t string, depth int) string {
	if t == "int" || g.chance(0.2) {
		return g.integer(depth)
	}
	return g.float(depth)
}

func (g *generator) float(depth int) string {
	if e := g.anywhere("float", depth); e != "" {
		return e
	}
	switch k := g.IntN(10); {
	case depth <= 0 || k < 3:
		return g.variableOr("float", 0.7)
	case k == 3:
		return "(-" + g.float(depth-1) + ")"
	case k == 4:
		return "float(" + g.integer(depth-1) + ")"
	case k == 5:
		return "math.sqrt(" + g.number("float", depth-1) + ")"
	}
	x, y := g.float(depth-1), g.number("float", depth-1)
	if g.chance(0.5) {
		x, y = y, x
	}
	return fmt.Sprintf("(%s %s %s)", x, oneOf(g, "+", "-", "*", "/"), y)
}

func (g *generator) condition(depth int) string {
	if e := g.anywhere("bool", depth); e != "" {
		return e
	}
	switch k := g.IntN(10); {
	case k == 0:
		return g.variableOr("bool", 0.8)
	case k == 1 && depth > 0:
		return "!(" + g.condition(depth-1) + ")"
	case k < 4 && depth > 0:
		return fmt.Sprintf("(%s %s %s)", g.condition(depth-1), oneOf(g, "&&", "||"), g.condition(depth-1))
	case k == 4:
		for _, v := range g.variables {
			if isOptional(v.typ) {
				return fmt.Sprintf("(%s %s nil)", v.name, oneOf(g, "==", "!="))
			}
		}
	}
	x, y := oneOf(g, "int", "float"), oneOf(g, "int", "float")
	return fmt.Sprintf("(%s %s %s)", g.expression(x, depth-1), oneOf(g, "<", "<=", ">", ">=", "==", "!="), g.expression(y, depth-1))
}

// object returns an expression whose type is a struct or an array, optional or not.
func (g *generator) object(t string, depth int) string {
	variables := g.having(t, false)
	if len(variables) > 0 && g.chance(0.5) {
		return oneOf(g, variables...).name
	}
	if (t == "Small" || t == "Big" && g.has("[]int") && g.has("[]float")) && depth >= 0 && g.chance(g.creating) {
		return g.create(t, depth)
	}
	if isOptional(t) {
		big := g.having("?Big", false)
		switch k := g.IntN(10); {
		case k < 2:
			return "nil"
		case k < 5 && len(big) > 0:
			return oneOf(g, big...).name + "?." + oneOf(g, generatedChains[t]...)
		case (k < 8 || len(variables) == 0) && g.has(t[1:]):
			return g.object(t[1:], depth)
		case len(variables) == 0:
			return "nil"
		}
	} else if optional := g.having("?"+t, false); len(optional) > 0 && depth > 0 && g.chance(0.2) {
		return fmt.Sprintf("(%s ?? %s)", oneOf(g, optional...).name, g.object(t, depth-1))
	}
	if e := g.anywhere(t, depth); e != "" {
		return e
	}
	switch {
	case len(variables) > 0:
		return oneOf(g, variables...).name
	case generatedFields[t] != nil && len(g.having("Big", false)) > 0:
		return g.field(t, 0)
	case len(g.having("[]"+t, false)) > 0:
		return g.element(t, 0)
	case t == "Small" || t == "Big" && g.has(t):
		return g.create(t, depth)
	}
	return g.literal(t, 0)
}

// create returns a new struct. The field name is omitted, because the generated code
// cannot use strings, and sometimes also those that can be nil.
func (g *generator) create(t string, depth int) string {
	depth = min(depth, 2) - 1
	fields := []string{"i: " + g.integer(depth), "f: " + g.number("float", depth), "b: " + g.condition(depth)}
	if t == "Big" {
		fields = []string{"Small: " + g.object("Small", depth), "n: " + g.integer(depth), "s: " + g.object("Small", depth),
			"ints: " + g.object("[]int", depth), "floats: " + g.object("[]float", depth)}
		for _, optional := range [][2]string{{"small", "?Small"}, {"big", "?Big"}, {"maybe", "?[]int"}} {
			if g.chance(0.6) {
				fields = append(fields, optional[0]+": "+g.object(optional[1], depth))
			}
		}
	}
	g.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
	return fmt.Sprintf("(%s{%s})", t, strings.Join(fields, ", "))
}
