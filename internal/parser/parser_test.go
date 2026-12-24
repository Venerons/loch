package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// describe writes an expression with explicit parentheses, to show how
// operators have been grouped.
func describe(expr ast.Expr) string {
	list := func(exprs []ast.Expr) string {
		var parts []string
		for _, e := range exprs {
			parts = append(parts, describe(e))
		}
		return strings.Join(parts, ", ")
	}
	switch e := expr.(type) {
	case nil:
		return ""
	case *ast.Ident:
		return e.Name
	case *ast.IntLit:
		return fmt.Sprint(e.Value)
	case *ast.FloatLit:
		return fmt.Sprint(e.Value)
	case *ast.StringLit:
		return fmt.Sprintf("%q", e.Value)
	case *ast.Interpolation:
		return fmt.Sprintf("interpolate(%q; %s)", e.Texts, list(e.Values))
	case *ast.ArrayLit:
		return "[" + list(e.Elements) + "]"
	case *ast.MapLit:
		var entries []string
		for _, entry := range e.Entries {
			entries = append(entries, describe(entry.Key)+": "+describe(entry.Value))
		}
		return "{" + strings.Join(entries, ", ") + "}"
	case *ast.FunctionLit:
		return "fn"
	case *ast.StructLit:
		var fields []string
		for _, field := range e.Fields {
			fields = append(fields, field.Name+": "+describe(field.Value))
		}
		return describe(e.Type) + "{" + strings.Join(fields, ", ") + "}"
	case *ast.TypeExpr:
		return "type(" + describeType(e.Type) + ")"
	case *ast.TypeAssertion:
		return describe(e.Object) + ".(" + describeType(e.Type) + ")"
	case *ast.Unary:
		return fmt.Sprintf("(%v%s)", e.Operator, describe(e.Operand))
	case *ast.Binary:
		return fmt.Sprintf("(%s %v %s)", describe(e.Left), e.Operator, describe(e.Right))
	case *ast.TypeTest:
		return fmt.Sprintf("(%s is %s)", describe(e.Value), describeType(e.Type))
	case *ast.IfExpr:
		return fmt.Sprintf("if(%s, %s, %s)", describe(e.Condition), describe(e.Then), describe(e.Else))
	case *ast.Selector:
		return describe(e.Object) + "." + e.Name
	case *ast.OptionalChain:
		return "chain(" + describe(e.Object) + ", " + describe(e.Rest) + ")"
	case *ast.Present:
		return "it"
	case *ast.Index:
		return describe(e.Object) + "[" + describe(e.Key) + "]"
	case *ast.Slice:
		return describe(e.Object) + "[" + describe(e.Low) + ":" + describe(e.High) + "]"
	case *ast.Call:
		spread := ""
		if e.Spread {
			spread = "..."
		}
		return describe(e.Function) + "(" + list(e.Arguments) + spread + ")"
	}
	return fmt.Sprintf("%T", expr)
}

func TestExpressions(t *testing.T) {
	tests := []struct{ source, want string }{
		{"1 + 2 * 3", "(1 + (2 * 3))"},
		{"1 * 2 + 3", "((1 * 2) + 3)"},
		{"1 - 2 - 3", "((1 - 2) - 3)"},
		{"(1 - (2 - 3)) * 4", "((1 - (2 - 3)) * 4)"},
		{"a ?? b || c && d == e + f * -g", "(a ?? (b || (c && (d == (e + (f * (-g)))))))"},
		{"!a.b[0](c)", "(!a.b[0](c))"},
		{"a + 1 is int && !(b is []T | string) || c.is", "((((a + 1) is int) && (!(b is ([]T | string)))) || c.is)"},
		{"a is ?m.T == {is: 1}", "((a is ?m.T) == {\"is\": 1})"},
		{"a[1:2][:2][1:][:]", "a[1:2][:2][1:][:]"},
		{"f(a, b...)", "f(a, b...)"},
		{"a?.b", "chain(a, it.b)"},
		{"-a.b?.c(d).e[0] ?? f", "((-chain(a.b, it.c(d).e[0])) ?? f)"},
		{"a?.b?.c.d", "chain(a, chain(it.b, it.c.d))"},
		{"(a?.b).c", "chain(a, it.b).c"},
		{"a?.[b?.c]?.(d, e...)?.[1:]", "chain(a, chain(it[chain(b, it.c)], chain(it(d, e...), it[1:])))"},
		{"a?.if", "chain(a, it.if)"},
		{"-9223372036854775808", "-9223372036854775808"},
		{"0xff + 0b11 + 0o17 + 1_000", "(((255 + 3) + 15) + 1000)"},
		{`{a: 1, "b": 2, [c]: 3, 4: 5,}`, `{"a": 1, "b": 2, c: 3, 4: 5}`},
		{"{a, b: 1, c}", `{"a": a, "b": 1, "c": c}`},
		{"P{a,\nb: 1,\nc,\n}", "P{a: a, b: 1, c: c}"},
		{"[1,\n2,\n]", "[1, 2]"},
		{`"a ${x + 1} b"`, `interpolate(["a " " b"]; (x + 1))`},
		{"[]int(x)[0]", "type([]int)(x)[0]"},
		{"[][]?int(x)", "type([][]?int)(x)"},
		{"map[string]int(x)", "type(map[string]int)(x)"},
		{"[][0]", "[][0]"},
		{"P{x: 1, y: a.B{}}", "P{x: 1, y: a.B{}}"},
		{"x.(int).(a.B)", "x.(int).(a.B)"},
		{`"${m["k"]}${y}"`, `interpolate(["" "" ""]; m["k"], y)`},
	}
	for _, test := range tests {
		file, err := Parse("test.loch", "var x = "+test.source)
		if err != nil {
			t.Errorf("%s: %v", test.source, err)
			continue
		}
		got := describe(file.Statements[0].(*ast.VarDecl).Values[0])
		if got != test.want {
			t.Errorf("%s:\ngot  %s\nwant %s", test.source, got, test.want)
		}
	}
}

func describeType(typ ast.Type) string {
	switch t := typ.(type) {
	case nil:
		return "_"
	case *ast.NamedType:
		name := t.Name
		if t.Module != "" {
			name = t.Module + "." + name
		}
		if len(t.Arguments) > 0 {
			name += "[" + describeTypes(t.Arguments) + "]"
		}
		return name
	case *ast.ArrayType:
		return "[]" + describeType(t.Element)
	case *ast.MapType:
		return "map[" + describeType(t.Key) + "]" + describeType(t.Value)
	case *ast.UnionType:
		var members []string
		for _, member := range t.Members {
			members = append(members, describeType(member))
		}
		return "(" + strings.Join(members, " | ") + ")"
	case *ast.OptionalType:
		return "?" + describeType(t.Base)
	case *ast.FunctionType:
		return "fn" + describeSignature(t.Signature)
	}
	return fmt.Sprintf("%T", typ)
}

func describeTypes(types []ast.Type) string {
	var parts []string
	for _, t := range types {
		parts = append(parts, describeType(t))
	}
	return strings.Join(parts, ", ")
}

// describeSignature gives a type to every parameter; _ means no name or type.
func describeSignature(s ast.Signature) string {
	var parameters []string
	for _, p := range s.Parameters {
		text := p.Name
		if text == "" {
			text = "_"
		}
		text += " "
		if p.Variadic {
			text += "..."
		}
		parameters = append(parameters, text+describeType(p.Type))
	}
	return "(" + strings.Join(parameters, ", ") + ") -> (" + describeTypes(s.Results) + ")"
}

func TestTypes(t *testing.T) {
	tests := []struct{ source, want string }{
		{"int", "int"},
		{"geometry.Point", "geometry.Point"},
		{"map[string][]?int", "map[string][]?int"},
		{"a | b.c | []int", "(a | b.c | []int)"},
		{"[]int | string", "([]int | string)"},
		{"[](int | string)", "[](int | string)"},
		{"map[a | b]c | d", "(map[(a | b)]c | d)"},
		{"?int | string", "(?int | string)"},
		{"?(int | string)", "?(int | string)"},
		{"fn() int | string", "fn() -> ((int | string))"},
		{"(fn() int) | string", "(fn() -> (int) | string)"},
		{"fn() | string", "(fn() -> () | string)"},
		{"fn(int | string, a.b | c)", "fn(_ (int | string), _ (a.b | c)) -> ()"},
		{"fn(a, b int | string)", "fn(a (int | string), b (int | string)) -> ()"},
		{"task[int | string]", "task[(int | string)]"},
		{"iter[string, ?int]", "iter[string, ?int]"},
		{"fn()", "fn() -> ()"},
		{"fn(int, int) int", "fn(_ int, _ int) -> (int)"},
		{"fn(string) (int, bool)", "fn(_ string) -> (int, bool)"},
		{"fn(prefix string, values ...int)", "fn(prefix string, values ...int) -> ()"},
		{"fn(a, b int)", "fn(a int, b int) -> ()"},
		{"fn(iter[int], a.b)", "fn(_ iter[int], _ a.b) -> ()"},
		{"fn(a []int, b iter[int])", "fn(a []int, b iter[int]) -> ()"},
		{"fn(...int) fn() int", "fn(_ ...int) -> (fn() -> (int))"},
	}
	for _, test := range tests {
		file, err := Parse("test.loch", "var x "+test.source)
		if err != nil {
			t.Errorf("%s: %v", test.source, err)
			continue
		}
		if got := describeType(file.Statements[0].(*ast.VarDecl).Type); got != test.want {
			t.Errorf("%s: got %s, want %s", test.source, got, test.want)
		}
	}
}

func TestSignatures(t *testing.T) {
	tests := []struct{ source, want string }{
		{"()", "() -> ()"},
		{"(a, b int) int", "(a int, b int) -> (int)"},
		{"(a, b, c)", "(a _, b _, c _) -> ()"},
		{"(a int, b)", "(a int, b _) -> ()"},
		{"(a, args...)", "(a _, args ..._) -> ()"},
		{"(f fn(int) bool) (int, string)", "(f fn(_ int) -> (bool)) -> (int, string)"},
	}
	for _, test := range tests {
		file, err := Parse("test.loch", "fn f"+test.source+" { }")
		if err != nil {
			t.Errorf("%s: %v", test.source, err)
			continue
		}
		got := describeSignature(file.Statements[0].(*ast.FunctionDecl).Function.Signature)
		if got != test.want {
			t.Errorf("%s: got %s, want %s", test.source, got, test.want)
		}
	}
}

// TestStatements checks that these programs are accepted. What they mean is
// tested by the scripts in testdata.
func TestStatements(t *testing.T) {
	tests := []string{
		"",
		";;",
		"var (\n  a = 1\n  b, c int = 2, 3\n)",
		"var a, b = f()",
		"if a { } else if b { } else { }",
		"if x := f(); x { }",
		"if ; x { }",
		"if f({a: 1}) { }",
		"if (fn () bool { return true })() { }",
		`if "${ {a: 1} }" == x { }`,
		"switch { }",
		"switch x := f(); x { case 1, 2..3: f(); g()\n case 4:\n default: }",
		"for { }",
		"for ;; { }",
		"for i := 0; i < 3; i++ { }",
		"for x in items { }",
		"for x, y in items { }",
		"for i in 0..<n - 1 { }",
		"outer: for { inner:\nfor { continue outer; break inner } }",
		"for { switch { default: continue } }",
		"fn () { f() }()",
		"fn f() { return }",
		"{ var x = 1 }",
		"a.b, c[0], _ = 1, 2, 3",
		"import \"std/a\"\nimport (\n  . \"./b\"\n  c \"../d-e\"\n)\nf()",
		"export var x, y = 1, 2",
		"export var (\n  x = 1\n)",
		"export alias A = int",
		"export fn f() { }",
		"throw f()",
		"try { } catch { }",
		"try { } catch e { } catch e a.B { } catch e []int { }",
		"defer a.b()",
		"type A struct { }",
		"type A struct {\n  x, y int\n  B\n  c.D\n  e []E\n}",
		"type A interface {\n  m(int) string\n  B\n}",
		"type A enum { X, Y = 5, Z, }",
		"type A enum { X = -3 }",
		"alias A = []byte",
		"spawn f()",
		"_ = channel[[]int](1)",
		"_ = channel[fn (int) int]()",
		"_ = a[fn () int { return 1 }()]",
		"_ = a[[]int(x)[0]]",
		"_ = a[[]int(x)[0]:]",
		"fn f[T any, K, V a.B[T] | int](x T) T { return x }",
		"type A[T any,] struct {\n  B[T]\n  c.D[T, int]\n  x ?A[T]\n}",
		"alias A[T any] = []T",
		"fn (a A[K, V]) m(x K) V { return a.x }",
		"fn f() iter[int] { yield 1; yield a, b; return }",
		"fn (a A) m() { yield f() }",
		"fn (a A) __add(b) A { return a }",
		"type A interface { __add(other B) C }",
		"_ = f[int, []string](x)",
		"_ = f[int | string, fn(int) int]",
		"_ = A[int]{x: 1}.x",
		"_ = b.A[int, ?string]{ }",
		"if a[0] { }",
		"for x in a[i] { }",
		"select { }",
		"a: select { case x := b.receive(): break a; case b.c.send(1):; default: }",
		"var t task[int, []string] = spawn a.b(1)",
		"_ = (spawn fn () { }()).wait()",
		"type A struct {\n  type string\n  in, map []int\n}",
		"_ = {type: 1, fn: 2}.type",
		"_ = A{type: 1}.return\nx.if = 2",
		"type A []int",
		"fn (a A) m() { }",
		"fn (a A) m(b, c int) int { return 1 }",
		"fn (a int) int { return a }(1)",
		"var x, ok = y.(int)",
		"if (p == P{a: 1}) { }",
		"switch x.(type) { case int, []string: f()\n default: }",
		"switch f(); v := x.(type) { case nil: }",
	}
	for _, source := range tests {
		if _, err := Parse("test.loch", source); err != nil {
			t.Errorf("%q: %v", source, err)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct{ source, want string }{
		{"var x = ", "1:9: expected an expression, found end of file"},
		{"var x = 1 2", "1:11: expected the end of the statement, found 2"},
		{"x := 1", "module variables must be declared with var"},
		{"fn f() { 1 := 2 }", "only names can appear on the left of :="},
		{"x + 1", "this expression is not used"},
		{"foo bar", "1:5: unexpected bar"},
		{"f() = 1", "cannot assign to this expression"},
		{"a?.b = 1", "cannot assign to an expression that contains ?.: use an if"},
		{"a?.b[0]++", "cannot assign to an expression that contains ?.: use an if"},
		{"a?.b?.c", "this expression is not used"},
		{"var a, b = c?.d()", "cannot assign 1 values to 2 variables"},
		{"var a = b?.", "expected identifier"},
		{"var a = b?.(int).(", "expected a type"},
		{"a, b += 1", "+= can only be applied to one variable"},
		{"var a, b = 1", "cannot assign 1 values to 2 variables"},
		{"a, b = 1, 2, 3", "cannot assign 3 values to 2 variables"},
		{"var x = [1,\n2\n]", "2:2: expected a comma before the end of the line"},
		{"var x = [1 2]", "expected a comma or ], found 2"},
		{"if { }", "expected a condition"},
		{"if x := f(); { }", "expected a condition"},
		{"var x = a is nil", "1:14: nil is not a type: use == nil"},
		{"var x = a is 1", "1:14: expected a type, found 1"},
		{"var is = 1", "found is"},
		{"if x {\n}\nelse { }", "3:1: expected an expression, found else"},
		{"var x = if a { 1 }", "1:19: expected else, found end of line: an if expression must always have a value"},
		{"var x = if a { } else { 2 }", "1:16: expected an expression, found }: each branch"},
		{"var x = if a { f(); 1 } else { 2 }", "1:21: expected }, found 1: each branch of an if expression contains only an expression"},
		{"var x = if a { throw e } else { 2 }", "1:16: expected an expression, found throw"},
		{"var x = if { 1 } else { 2 }", "1:12: expected a condition"},
		{"var x = if y = 1; a { 1 } else { 2 }", "1:12: in an if expression, only a declaration with := can precede"},
		{"var x = if a { 1 } else { 2 } + 3", "1:31: unexpected +: an if expression used as an operand must be in parentheses"},
		{"var x = if a { 1 } else { 2 }.y", "1:30: unexpected .: an if expression used as an operand"},
		{"var x = if a { 1 } else { 2 }\n  .y", "2:3: unexpected .: an if expression used as an operand"},
		{"var x = 1 + if a { 1 } else { 2 }", "1:13: unexpected if: an if expression used as an operand"},
		{"var x = -if a { 1 } else { 2 }", "1:10: unexpected if: an if expression used as an operand"},
		{"for if a { b } else { c } { }", "1:5: expected an expression, found if (here, an if expression must be in parentheses)"},
		{"if a { 1 } else { 2 }", "this expression is not used"},
		{"var x = P{a\n}", "1:12: expected a comma before the end of the line"},
		{"var x = {a\nb: 1}", "1:11: expected a comma before the end of the line"},
		{"var x = P{type}", "1:15: expected :, found }"},
		{"var x = {type}", "expected an expression, found type"},
		{"var x = {a.b}", "1:13: expected :, found }"},
		{"var x = P{a.b}", "1:12: expected :, found ."},
		{"for x in {a: 1} { }", "map and struct literals must be in parentheses"},
		{"for i, j in 1..2 { }", "a range gives only one value"},
		{"for ;; i := 1 { }", "cannot declare variables in the last part"},
		{"switch { default: default: }", "a switch can have only one default clause"},
		{"break", "break outside a loop, switch or select"},
		{"switch { default: continue }", "continue outside a loop"},
		{"for { fn () { break }() }", "break outside a loop, switch or select"},
		{"for { break x }", "no enclosing statement has the label x"},
		{"a: switch { default: for { continue a } }", "a is not the label of a loop"},
		{"a: for { a: for { } }", "label a is already used"},
		{"a: f()", "only for, switch and select statements can have a label"},
		{"return", "return outside a function"},
		{"yield 1", "1:1: yield outside a function"},
		{"fn f() { yield }", "expected an expression, found }"},
		{"fn f() { yield 1, 2, 3 }", "yield produces one value or a pair of values, not 3"},
		{"fn f(a..., b) { }", "only the last parameter can be variadic"},
		{"var x fn(a []int, iter[int])", "either all the parameters have a name, or none"},
		{"fn f(a, b, a) { }", "there are two parameters named a"},
		{"f(a..., b)", "only the last argument can be followed by ..."},
		{"var x = 9223372036854775808", "is too large"},
		{"var x = 0xFFFFFFFFFFFFFFFF", "is too large"},
		{"var x = \"${}\"", "expected an expression, found } in string"},
		{"fn f() {", "expected }, found end of file"},
		{"}", "expected an expression, found }"},
		{"f()\nimport \"std/os\"", "2:1: imports must come before everything else"},
		{"{ export var x = 1 }", "only declarations at the top level of a module can be exported"},
		{"export f()", "1:8: expected a declaration after export, found f"},
		{"export fn () { }()", "expected a declaration after export"},
		{"export fn (t T) m() { }", "methods are not exported"},
		{`import "math"`, "the path of a module must begin with std/, ./ or ../"},
		{`import "./a.loch"`, "the extension .loch must be omitted"},
		{`import "./my-lib"`, "\"my-lib\" cannot be the name of a module"},
		{`import "./type"`, "\"type\" cannot be the name of a module"},
		{`import "../.."`, "cannot be the name of a module"},
		{"try { }", "expected catch on the same line as the closing brace"},
		{"try { }\ncatch { }", "expected catch on the same line as the closing brace, found end of line"},
		{"defer f", "defer must be followed by a function call"},
		{"defer a?.f()", "the call after defer cannot depend on ?.: use an if"},
		{"spawn a?.f()", "the call after spawn cannot depend on ?.: use an if"},
		{"fn f() { fn (t T) m() { } }", "methods can only be declared at the top level"},
		{"fn (t T) m(t) { }", "the parameter t has the same name as the receiver"},
		{"fn (t []int) m() { }", "expected identifier, found ["},
		{"type A[T] struct { }", "the type parameter T has no constraint: to accept all types, write T any"},
		{"type A[T, T any] struct { }", "there are two type parameters named T"},
		{"fn f[]() { }", "expected a type parameter between the brackets"},
		{"fn f() { fn g[T any]() { } }", "generic types and functions can only be declared at the top level"},
		{"fn (a A) f[T any]() { }", "a method cannot have type parameters: use a function, which can also be called as x.f(...)"},
		{"type A struct { x int; x int }", "there are two fields named x"},
		{"type A struct { x }\nvar x = []int", "2:14: expected ( and a value to convert"},
		{"type A interface { m(); m() }", "there are two methods named m"},
		{"type A = int", "1:8: type creates a new type: to give another name to a type, use alias A = ..."},
		{"alias A int", "expected =, found int"},
		{"var type = 1", "expected identifier, found type"},
		{"select { case f(): }", "1:15: a case of select must be channel.send(value) or channel.receive()"},
		{"select { case a.receive(1): }", "a case of select must be"},
		{"select { case x := a.send(1): }", "send does not return a value"},
		{"select { default: ; default: }", "only one default clause"},
		{"for { select { case a.receive(): continue x } }", "no enclosing statement has the label x"},
		{"spawn f", "1:7: spawn must be followed by a function call"},
		{"var x int[]", "an array type is written []int"},
		{"type A enum { }", "an enum must have at least one enumerator"},
		{"type A enum { X, X }", "there are two enumerators named X"},
		{"type A enum { X = 3, Y = 3 }", "the values of an enum must be increasing"},
		{"type A enum { X = f }", "must be an integer literal"},
		{"f(x.(type))", "1:4: x.(type) can only be used in the header of a switch"},
		{"if x.(type) { }", "x.(type) can only be used in the header of a switch"},
		{"switch f(x.(type)) { }", "x.(type) can only be used in the header of a switch"},
		{"switch v := x { }", "expected x.(type) after :="},
		{"var a, b, c = x.(int)", "cannot assign 1 values to 3 variables"},
	}
	for _, test := range tests {
		_, err := Parse("test.loch", test.source)
		if err == nil {
			t.Errorf("%q: no error, want %q", test.source, test.want)
		} else if !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: got error %q, want %q", test.source, err, test.want)
		}
	}
}

func TestEntries(t *testing.T) {
	complete := []string{"1 + 2", "var x = 1", "x", "fn f() {\n}", "a, b = 1, 2"}
	for _, source := range complete {
		if _, err := ParseEntry("test", source); err != nil {
			t.Errorf("%q: %v", source, err)
		}
	}

	tests := []struct {
		source     string
		incomplete bool
	}{
		{"fn f() {", true},
		{"fn f() {\n  g()\n", true},
		{"1 +", true},
		{"f(1,", true},
		{"var x =", true},
		{"var x = if a {", true},
		{"var x = if a {\n  1\n} else {\n", true},
		{"/* comment", true},
		{"`string", true},
		{`"string`, false},
		{"1 2", false},
		{"[1", false}, // in a file, too, a newline is not allowed here
		{"{ 1 }", false},
		{"return", false},
	}
	for _, test := range tests {
		_, err := ParseEntry("test", test.source)
		syntaxError, ok := err.(*token.Error)
		if !ok {
			t.Errorf("%q: got error %v, want a *token.Error", test.source, err)
		} else if syntaxError.Incomplete != test.incomplete {
			t.Errorf("%q: got incomplete %v, want %v", test.source, syntaxError.Incomplete, test.incomplete)
		}
	}
}

func TestParseLibrary(t *testing.T) {
	const source = "export fn f[T any](x T) []T // a comment\nfn g()\nfn h() { }"
	tree, err := ParseLibrary("std/test", source)
	if err != nil {
		t.Fatal(err)
	}
	for i, hasBody := range []bool{false, false, true} {
		n := tree.Statements[i].(*ast.FunctionDecl)
		if (n.Function.Body != nil) != hasBody {
			t.Errorf("%s: got body %v", n.Name, n.Function.Body)
		}
	}
	if _, err := Parse("test.loch", source); err == nil {
		t.Error("a function without a body is accepted in an ordinary file")
	}
	if _, err := ParseLibrary("std/test", "var f = fn ()"); err == nil {
		t.Error("a function literal without a body is accepted")
	}
}
