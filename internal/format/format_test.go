package format

import (
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/stdlib"
	"github.com/venerons/loch/internal/token"
)

// The programs are written in raw strings, where the first line break is only
// there for readability.
var tests = []struct{ name, source, want string }{
	{"empty file", "\n\n  \n", ""},
	{"only comments", "\n\n  // a\n\n\n\n/* b */\n", "// a\n\n/* b */\n"},
	{"byte order mark and Windows lines", "\uFEFFvar a = 1 // one\r\nvar b = `x\r\ny`\r\n", "var a = 1 // one\nvar b = `x\r\ny`\n"},

	{"operators", `
var a=1+2*-3 ; var b = ! c&&d||e??f
var c=-a - -b+(+a)^^b&1|2<<3
a+=1;a ++;b[ a ]=a . b . c
`, `
var a = 1 + 2 * -3; var b = !c && d || e ?? f
var c = -a - -b + (+a) ^ ^b & 1 | 2 << 3
a += 1; a++; b[a] = a.b.c
`},
	{"necessary spaces", `
var a = - - b
var c ? ? int = 5 .double()
var d = "a"+"b"
`, `
var a = - -b
var c ? ?int = 5 .double()
var d = "a" + "b"
`},
	{"literals", `
var a = [ 1,2 , 3 ]; var b = { x:1, "y" : 2, [ k ] :3 }; var c = { }; var d = Point { x : 1 }
var e = geometry . Stack [ int ] { items : [ ] }
var f = {type:"a",if:{b:1}}.type
f({a : 1}, [{ }])
`, `
var a = [1, 2, 3]; var b = {x: 1, "y": 2, [k]: 3}; var c = {}; var d = Point{x: 1}
var e = geometry.Stack[int]{items: []}
var f = {type: "a", if: {b: 1}}.type
f({a: 1}, [{}])
`},
	{"optional chains", `
var a = b ?. c ?. [ 0 ] ?. ( 1,d ) . e ?? - f?.g
var h = i?.if?. [ 1 : ]
  ?.j
      ?.(k)
`, `
var a = b?.c?.[0]?.(1, d).e ?? -f?.g
var h = i?.if?.[1:]
  ?.j
  ?.(k)
`},
	{"strings are not changed", "var a=\"\\u00e9  ${ b+\"${ c }  \" }  ${{a:1}}\\$\"\nif x {\nvar b=`\n   raw ${x}\n`+`c`\n}\n",
		"var a = \"\\u00e9  ${b + \"${c}  \"}  ${{a: 1}}\\$\"\nif x {\n  var b = `\n   raw ${x}\n` + `c`\n}\n"},
	{"numbers are not changed", "f(0XFF,1_000,.5,1.,1E3)", "f(0XFF, 1_000, .5, 1., 1E3)\n"},
	{"indexes, slices and ranges", `
var a = b [ 1 ] [ i+1 : ] + b [ : n ] + b [ i : n ]
for i in 0 .. n-1 { }
for i in - 1 ..< n { f( ) ( ) }
`, `
var a = b[1][i + 1:] + b[:n] + b[i:n]
for i in 0..n - 1 { }
for i in -1..<n { f()() }
`},
	{"types", `
var a [ ] int; var b map [ string ] [ ] ? int; var c ?( int|string ); var d fn ( int,... string ) ( int,bool ) = e
var f fn ( a , b int , c ... int ) [ ] int; var g Stack [ [ ] int ]
type A [ T,U any ] [ ] T
type B struct{ a,b int ; c [ ] int; type fn ( ) ; Animal }
type C interface{ next ( ) ( T,bool ) ; Other }
type D enum{ X=- 1,Y }
type E struct{ }
alias F [ T number ] = map [ T ] struct{ a int }
`, `
var a []int; var b map[string][]?int; var c ?(int | string); var d fn(int, ...string) (int, bool) = e
var f fn(a, b int, c ...int) []int; var g Stack[[]int]
type A[T, U any] []T
type B struct { a, b int; c []int; type fn(); Animal }
type C interface { next() (T, bool); Other }
type D enum { X = -1, Y }
type E struct { }
alias F[T number] = map[T]struct { a int }
`},
	{"functions", `
export fn f [ T any ] ( a T,b ... T ) [ ] T{ return [ ]T ( b ) }
fn ( p Point ) add ( o Point ) ( Point , int ){ return p,1 }
fn g ( a , b ... ) ? int { f ( a,b ... ) }
var h = fn ( x ) { return x } ( 1 )
var i = [ fn ( ) { } , a [ fn ( ) int { return 1 } ( ) ] ]
var j = channel [ [ ] int | string ] ( 1 ) ; var k = map [ string ] int ( x )
`, `
export fn f[T any](a T, b ...T) []T { return []T(b) }
fn (p Point) add(o Point) (Point, int) { return p, 1 }
fn g(a, b...) ?int { f(a, b...) }
var h = fn (x) { return x }(1)
var i = [fn () { }, a[fn () int { return 1 }()]]
var j = channel[[]int | string](1); var k = map[string]int(x)
`},
	{"statements", `
import . "./a" ; import b "./b"
import ( . "./c" )
if x:=f ( );x>1{ a ( ) } else if ! b{ } else{ c ( ) }
for ; ; { break }
for i:=0;i<3;i ++{ continue }
try{ throw e } catch e ? error{ } catch{ }
switch x . ( type ){ case ? int , nil:f( ); default:g( ) }
select{ case v:=c . receive( ):f( v ) }
var t = spawn f( )
var u, v = x . ( [ ] int )
`, `
import . "./a"; import b "./b"
import (. "./c")
if x := f(); x > 1 { a() } else if !b { } else { c() }
for ; ; { break }
for i := 0; i < 3; i++ { continue }
try { throw e } catch e ?error { } catch { }
switch x.(type) { case ?int, nil: f(); default: g() }
select { case v := c.receive(): f(v) }
var t = spawn f()
var u, v = x.([]int)
`},

	{"indentation", `
    fn f() {
if a {
      b()
    } else {
c()
}
}
var x = {
a: [
1,
2,
],
}
type T struct {
a int
}
`, `
fn f() {
  if a {
    b()
  } else {
    c()
  }
}
var x = {
  a: [
    1,
    2,
  ],
}
type T struct {
  a int
}
`},
	{"clauses", `
switch x {
case 1:
a()
case 2, 3: b()
c()
default:

outer:
for {
break outer
}
}
`, `
switch x {
  case 1:
    a()
  case 2, 3: b()
    c()
  default:
    outer:
    for {
      break outer
    }
}
`},
	{"clauses are not fields", `
var a = {
default: 1,
case: 2,
}
type B struct {
case int
default int
if int; for int
}
`, `
var a = {
  default: 1,
  case: 2,
}
type B struct {
  case int
  default int
  if int; for int
}
`},
	{"brackets opened on the same line", `
list.each(fn (x) {
f({
a: x,
}, [
1,
])
}, 1)
`, `
list.each(fn (x) {
  f({
    a: x,
  }, [
    1,
  ])
}, 1)
`},
	{"statements on several lines", `
var a = b +
c +
d(
1,
2 +
3,
)
if a &&
b {
c()
}
fn f(a int,
b int) {
return a,
b
}
var g = a ??
fn () {
b()
}
list.
map(f).
filter(fn (x) {
return x
})
for i := 0;
i < 3; i++ {
f()
}
`, `
var a = b +
  c +
  d(
    1,
    2 +
      3,
  )
if a &&
  b {
  c()
}
fn f(a int,
  b int) {
  return a,
    b
}
var g = a ??
  fn () {
    b()
  }
list.
  map(f).
  filter(fn (x) {
    return x
  })
for i := 0;
  i < 3; i++ {
  f()
}
`},
	{"empty lines", `


a()



b()
fn f() {

c()


}

switch x {

case 1:

a()

case 2:
}


`, `
a()

b()
fn f() {
  c()
}

switch x {
  case 1:
    a()

  case 2:
}
`},
	{"redundant semicolons", `
;a();
b(); // comment
;;
fn f() { ;c();; d(); }
switch x { case 1: ; e(); }
var ( g = 1; h = 2; )
i();`, `
a()
b() // comment
fn f() { c(); d() }
switch x { case 1: e() }
var (g = 1; h = 2)
i()
`},

	{"comments at the end of a line", `
a() // 1
long_name()    // 2
if x {// 3
b() /* 4 */
}

c()    // 5
d()
e()// 6
f() /* 7
*/
g() // 8
`, `
a()         // 1
long_name() // 2
if x {      // 3
  b()       /* 4 */
}

c() // 5
d()
e() // 6
f() /* 7
*/
g() // 8
`},
	{"comments after a raw string", "a() // 1\nb(`x\ny`) // 2\nccc() // 3\n", "a() // 1\nb(`x\ny`)   // 2\nccc() // 3\n"},
	{"comments inside a line", `
f(/* a */x/* b */,y/* c */)
var a/* d */=/* e */1
fn g(/* f */) { /* g */ }
`, `
f(/* a */ x /* b */, y /* c */)
var a /* d */ = /* e */ 1
fn g(/* f */) { /* g */ }
`},
	{"comments on their own line", `
      // before
fn f() {
// first
a()
// last
}
g(
// argument
1,
// end
)
var a = 1 +
// two
2
/* general
     /* nested */
 */
`, `
// before
fn f() {
  // first
  a()
  // last
}
g(
  // argument
  1,
  // end
)
var a = 1 +
  // two
  2
/* general
     /* nested */
 */
`},
	{"comments between clauses", `
switch x {
// the first
case 1:
  // nothing to do
// the second
case 2:
a()
// the end
}
`, `
switch x {
  // the first
  case 1:
    // nothing to do
  // the second
  case 2:
    a()
    // the end
}
`},
	{"abbreviated fields", `
var a=P{ x,y :1 , z }; var b={ x }
f({ x,
y }, if c{{x}}else{P{ x }})
`, `
var a = P{x, y: 1, z}; var b = {x}
f({x,
  y}, if c { {x} } else { P{x} })
`},
	{"type tests", `
if a  is[]int&&! (b is ? (c|d)) {f(a is fn (int)string,{is:1}.is)}
`, `
if a is []int && !(b is ?(c | d)) { f(a is fn(int) string, {is: 1}.is) }
`},
	{"if expressions", `
var a=if b{1}else if c>0{-1}else{{d:1}}
var e = "x${ if b { 1 }else{ 2 } }"+(if b{1}else{2})
var f=if g:=h();g{
1
}else if i{ // j
[1,
2]
} else {
// k
fn(x) {
return x
}
}
var l=
if b{
1
}else{
2
}
m({if:1,n:if b{
1;
}else{
2
}}, if o:=1 ;
o>0 { p }else{
q
}, if r&&
s{
t
}else{u})
x = if v{if w{
1
}else{
2
}}else{3}
`, `
var a = if b { 1 } else if c > 0 { -1 } else { {d: 1} }
var e = "x${if b { 1 } else { 2 }}" + (if b { 1 } else { 2 })
var f = if g := h(); g {
  1
} else if i { // j
  [1,
    2]
} else {
  // k
  fn (x) {
    return x
  }
}
var l =
  if b {
    1
  } else {
    2
  }
m({if: 1, n: if b {
  1
} else {
  2
}}, if o := 1;
  o > 0 { p } else {
  q
}, if r &&
  s {
  t
} else { u })
x = if v { if w {
  1
} else {
  2
} } else { 3 }
`},
	{"lines that begin with a period", `
var a = xs
.sorted() // b
// c

.map_all(fn (x) int {
return x
})
.length
if a
.b { c() }
f({
a: b
.c,
})
`, `
var a = xs
  .sorted() // b
  // c

  .map_all(fn (x) int {
    return x
  })
  .length
if a
  .b { c() }
f({
  a: b
    .c,
})
`},
	{"imports that begin with a period", `
import (
"./a"
. "./b"
)
`, `
import (
  "./a"
  . "./b"
)
`},
	{"comments that continue the one above", `
a(1) // a long
     // comment
// another
b()

{ // block
  // statement
long_name() // call
}
`, `
a(1) // a long
     // comment
// another
b()

{ // block
  // statement
  long_name() // call
}
`},
}

func TestSource(t *testing.T) {
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source, want := test.source, strings.TrimPrefix(test.want, "\n")
			got, err := Source("test.loch", source)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			checkResult(t, source, got)
		})
	}
}

func TestSyntaxErrors(t *testing.T) {
	for _, source := range []string{"var = 1", "f(", "\"a", "/* a"} {
		_, err := Source("test.loch", source)
		var syntaxError *token.Error
		if !errors.As(err, &syntaxError) {
			t.Errorf("%q: got error %v, want a syntax error", source, err)
		}
	}
}

// checkResult verifies what must be true for every program: the formatted one
// has the same syntax tree and the same comments, and formatting it again does
// not change it.
func checkResult(t *testing.T, source, formatted string) {
	t.Helper()
	again, err := Source("test.loch", formatted)
	if err != nil {
		t.Fatal(err)
	}
	if again != formatted {
		t.Errorf("formatting it again gives:\n%s\nafter:\n%s", again, formatted)
	}
	if !reflect.DeepEqual(tree(t, source), tree(t, formatted)) {
		t.Errorf("the syntax tree has changed; source:\n%s\nresult:\n%s", source, formatted)
	}
	if before, after := comments(t, source), comments(t, formatted); !reflect.DeepEqual(before, after) {
		t.Errorf("the comments have changed from %q to %q", before, after)
	}
}

// tree returns the syntax tree of a program, without the positions.
func tree(t *testing.T, source string) *ast.File {
	t.Helper()
	file, err := parser.Parse("test.loch", source)
	if err != nil {
		t.Fatalf("%v in:\n%s", err, source)
	}
	clearPositions(reflect.ValueOf(file))
	return file
}

func clearPositions(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			clearPositions(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			clearPositions(v.Index(i))
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[token.Position]() {
			v.SetZero()
			return
		}
		for i := range v.NumField() {
			clearPositions(v.Field(i))
		}
	}
}

func comments(t *testing.T, source string) []string {
	t.Helper()
	items, err := read("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, i := range items {
		if i.Kind == token.Comment {
			list = append(list, i.source)
		}
	}
	return list
}

// scripts calls test for all the scripts in testdata that are syntactically
// valid, and for the programs in examples.
func scripts(t *testing.T, test func(t *testing.T, source string)) {
	for _, directory := range []string{"testdata", "examples", "benchmarks"} {
		scriptsIn(t, filepath.Join("..", "..", directory), test)
	}
}

func scriptsIn(t *testing.T, root string, test func(t *testing.T, source string)) {
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".loch" {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, err := parser.Parse(path, string(source)); err != nil {
			return nil
		}
		name, _ := filepath.Rel(root, path)
		t.Run(name, func(t *testing.T) { test(t, string(source)) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestScripts verifies that the scripts in testdata and examples are in the
// canonical format.
func TestScripts(t *testing.T) {
	scripts(t, func(t *testing.T, source string) {
		formatted, err := Source("test.loch", source)
		if err != nil {
			t.Fatal(err)
		}
		if formatted != source {
			t.Error("the script is not formatted: use loch fmt")
		}
		checkResult(t, source, formatted)
	})
}

// TestLibrary verifies that the modules of the standard library are in the
// canonical format. Their functions may have no body, which is not valid
// elsewhere: an empty one takes its place.
func TestLibrary(t *testing.T) {
	bodiless := regexp.MustCompile(`(?m)^((export )?fn .*[^{}\n])$`)
	for _, path := range stdlib.Paths() {
		source, _ := stdlib.Source(path)
		source = bodiless.ReplaceAllString(source, "$1 { }")
		if formatted, err := Source(path, source); err != nil || formatted != source {
			t.Errorf("%s is not formatted (error: %v); it should be:\n%s", path, err, formatted)
		}
	}
}

// TestSpaces verifies that the result does not depend on the spaces in the
// source, by changing those of the scripts at random. It leaves out the
// comments, whose position in the source does matter in some cases.
func TestSpaces(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	scripts(t, func(t *testing.T, source string) {
		plain := rewrite(t, source, func(before, after item) string {
			if before.Pos.Line < after.Pos.Line {
				return strings.Repeat("\n", after.Pos.Line-before.endLine)
			}
			return " "
		})
		want, err := Source("test.loch", plain)
		if err != nil {
			t.Fatal(err)
		}
		changed := rewrite(t, plain, func(before, after item) string {
			space := strings.Repeat(" ", random.IntN(3))
			if space == "" && before.Pos.Line == after.Pos.Line && wouldMerge(before, after) {
				space = "\t"
			}
			return strings.Repeat("\n", after.Pos.Line-before.endLine) + space
		})
		got, err := Source("test.loch", changed)
		if err != nil {
			t.Fatalf("%v in:\n%s", err, changed)
		}
		if got != want {
			t.Errorf("got:\n%s\nwant:\n%s\nfrom:\n%s", got, want, changed)
		}
	})
}

// TestRandomLayout inserts line breaks, comments and semicolons in the scripts,
// wherever they are possible, and verifies that formatting them is safe.
func TestRandomLayout(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	pick := func(list ...string) string { return list[random.IntN(len(list))] }
	scramble := func(t *testing.T, source string, emptyStatements bool) string {
		interpolations := 0 // where line breaks are not allowed
		return rewrite(t, source, func(before, after item) string {
			switch before.Kind {
			case token.StringHead:
				interpolations++
			case token.StringTail:
				interpolations--
			}
			switch {
			case interpolations > 0:
				return pick(" ", " ", "  ", " /* c */ ")
			case before.isAutomatic() && !emptyStatements:
				return pick("", "", "", "  ", "\n\n", "// c\n", "    // c\n  // d\n", "/* c */", "/* c\nd */")
			case before.isAutomatic():
				return pick("", "", "", "  ", "\n\n", "// c\n", "    // c\n  // d\n", "/* c */", "/* c\nd */", ";", ";;\n")
			case after.isAutomatic():
				return pick("", "", "", " // c", " // c\n // c", " // c\n       // c", ";", " ; // c", "/* c */", " /* c */ ; /* d */", " /* c\n */ ")
			case endsOperand(before.Kind) && (after.Kind == token.Dot || after.Kind == token.OptionalDot):
				return pick(" ", " ", "\n", "\n\n  ", " // c\n", " // c\n  // d\n\n", " /* c\n */ ")
			case endsOperand(before.Kind) || before.Kind == token.Break || before.Kind == token.Continue ||
				before.Kind == token.Return || before.Kind == token.Increment || before.Kind == token.Decrement:
				return pick(" ", " ", "  ", " /* c */ ") // a line break would end the statement
			}
			space := pick(" ", " ", " ", " ", "  ", " /* c */ ", " /* c\n */ ", "\n", " // c\n", "\n\n\n", "\n  // c\n", "// c\n    // d\n")
			if before.Kind == token.Slash {
				return " " + space // otherwise, the operator would become part of the comment
			}
			return space
		})
	}
	scripts(t, func(t *testing.T, source string) {
		// Empty statements are not allowed everywhere, for instance not among
		// the fields of a struct: in that case, try again. In a program with many
		// structs it is almost impossible to avoid them by chance, so the last
		// attempts have none.
		var changed string
		for attempts := 50; attempts > 0; attempts-- {
			changed = scramble(t, source, attempts > 10)
			if _, err := parser.Parse("test.loch", changed); err == nil {
				break
			}
		}
		formatted, err := Source("test.loch", changed)
		if err != nil {
			t.Fatalf("%v in:\n%s", err, changed)
		}
		checkResult(t, changed, formatted)
	})
}

// rewrite writes a program again without its comments, with the result of
// between between each token and the next. A semicolon inserted automatically
// becomes a line break.
func rewrite(t *testing.T, source string, between func(before, after item) string) string {
	t.Helper()
	items, err := read("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	var previous item
	for _, i := range items {
		if i.Kind == token.Comment {
			continue
		}
		if previous.source != "" || previous.isAutomatic() {
			text.WriteString(between(previous, i))
		}
		if i.isAutomatic() {
			text.WriteString("\n")
		}
		text.WriteString(i.source)
		previous = i
	}
	return text.String()
}
