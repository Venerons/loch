# Introduction

This is the reference manual for the Loch programming language.

Loch is an interpreted scripting language with a simple, Go-like syntax. It is meant for the same kind of programs as Python, Lua or JavaScript on Node.js: scripts, command-line tools, small servers and other programs where quick development matters more than raw speed.

Loch is *gradually typed*. Every value knows its own type at run time, as in Python or Lua, and type annotations are optional. Where annotations are present, or where types can be inferred, a checker verifies the program before it runs; where they are absent, values are dynamic and checked as the program executes. A strict mode reports every place where a type is missing, for programs that want the guarantees of a statically typed language.

Errors are reported with exceptions (`throw`, `try`/`catch`), and resources are released with `defer`. Concurrency is expressed with tasks and channels, scheduled cooperatively: only one task runs Loch code at a time, and tasks switch when one of them waits, for instance for I/O.

The reference runtime is written in Go. The design takes ideas from several languages:

- from **Go**: the syntax, structs and methods, interfaces, lightweight tasks (goroutines in Go), channels and `select`;
- from **TypeScript** and **Python**: gradual typing, union types, a strict mode, exceptions, and modules as files;
- from **Lua** and **JavaScript**: dynamic objects with field access by name, and metamethods;
- from **Nim**: uniform function call syntax, range expressions and iterator functions with `yield`;
- from **Swift**, **Kotlin** and **Zig**: optional types `?T` with narrowing, and block-scoped `defer`.

In this document, *check time* denotes the analysis performed before execution, and *run time* denotes execution.

# Notation

The syntax is specified using a variant of Extended Backus-Naur Form (EBNF):

```
Production  = production_name "=" [ Expression ] "." .
Expression  = Term { "|" Term } .
Term        = Factor { Factor } .
Factor      = production_name | token [ "…" token ] | Group | Option | Repetition .
Group       = "(" Expression ")" .
Option      = "[" Expression "]" .
Repetition  = "{" Expression "}" .
```

`|` denotes alternation, `()` grouping, `[]` an optional part and `{}` repetition (zero or more times). Lowercase production names identify lexical tokens; non-terminals are in CamelCase. Lexical tokens are enclosed in double quotes `""` or back quotes. The form `a … b` denotes the characters from `a` through `b`. The ellipsis `…` is also used informally in examples.

# Lexical elements

## Source code

Source code is Unicode text encoded in UTF-8, stored in files with the extension `.loch`. Identifiers and keywords are case-sensitive. A byte order mark at the beginning of a file is ignored.

```
newline        = /* the Unicode code point U+000A */ .
unicode_char   = /* an arbitrary Unicode code point except newline */ .
unicode_letter = /* a Unicode code point categorized as a Letter */ .
unicode_digit  = /* a Unicode code point categorized as "Number, decimal digit" */ .

letter         = unicode_letter | "_" .
decimal_digit  = "0" … "9" .
binary_digit   = "0" | "1" .
octal_digit    = "0" … "7" .
hex_digit      = "0" … "9" | "A" … "F" | "a" … "f" .
```

## Comments

There are two forms of comments:

1. *Line comments* start with `//` and stop at the end of the line.
2. *General comments* start with `/*` and stop with the matching `*/`. General comments nest, so that code containing comments can be commented out.

```
// inline comment

/* a general comment
   /* with a nested comment */
   that continues here */
```

A comment that immediately precedes a top-level declaration, with no blank line in between, is the *documentation comment* of that declaration.

## Tokens

Tokens form the vocabulary of the Loch language. There are four classes: identifiers, keywords, operators and punctuation, and literals. White space, formed from spaces (U+0020), horizontal tabs (U+0009), carriage returns (U+000D), and newlines (U+000A), is ignored except as it separates tokens that would otherwise combine into a single token. Also, a newline or end of file may trigger the insertion of a semicolon. While breaking the input into tokens, the next token is the longest sequence of characters that form a valid token.

## Semicolons

The formal syntax uses semicolons `;` as terminators in a number of productions. Programs may omit most of these semicolons using the following two rules:

1. When the input is broken into tokens, a semicolon is automatically inserted into the token stream immediately after a line's final token if that token is
    - an identifier
    - an integer, floating-point, or string literal
    - one of the keywords `break`, `continue`, or `return`
    - one of the operators and punctuation `++`, `--`, `)`, `]`, or `}`

    unless the next line continues it: blank lines and comments aside, it begins with a period followed by a name or by `(`, that is, with a [selector](#selectors) or a [type assertion](#type-assertions); or it begins with [`?.`](#optional-chains).
2. To allow complex statements to occupy a single line, a semicolon may be omitted before a closing `)` or `}`.

As a consequence, an opening brace `{` must be on the same line as the statement it belongs to, and a long chain of calls can have one call on each line:

```
var recent = pages
  .sorted_by(by_date)
  .reversed()
```

Code examples in this document elide semicolons using these rules.

## Identifiers

Identifiers name program entities such as variables and types. An identifier is a sequence of one or more letters and digits. The first character in an identifier must be a letter. By convention, Loch uses `snake_case` for variables and functions and `PascalCase` for types.

```
identifier = letter { letter | unicode_digit } .
```

```
a
_x9
user_name
αβ
```

Identifiers that begin with two underscores (`__`) are reserved for [metamethods](#metamethods). The identifier `_` is the *blank identifier*: a value assigned to it is discarded.

## Keywords

The following keywords are reserved and may not be used as identifiers. They can only be used as the names of struct fields and of map entries, where they cannot have their usual meaning: `{type: "a"}`, `event.type`.

```
alias        defer        if           return       try
break        else         import       select       type
case         enum         in           spawn        var
catch        export       interface    struct       yield
continue     fn           is           switch
default      for          map          throw
```

```
MemberName = identifier | keyword .
```

## Operators and punctuation

The following character sequences represent operators (including assignment operators) and punctuation:

```
+    &     +=    &=     &&    ==    !=    (    )
-    |     -=    |=     ||    <     <=    [    ]
*    ^     *=    ^=           >     >=    {    }
/    <<    /=    <<=    ++    =     :=    ,    ;
%    >>    %=    >>=    --    !     ...   .    :
?    ??    ?.    ..    ..<
```

## Integer literals

An integer literal is a sequence of digits representing an integer value. An optional prefix sets a non-decimal base: `0b` or `0B` for binary, `0o` or `0O` for octal, and `0x` or `0X` for hexadecimal. A decimal literal other than `0` may not begin with `0`. For readability, an underscore `_` may appear after a base prefix or between successive digits.

```
int_lit        = decimal_lit | binary_lit | octal_lit | hex_lit .
decimal_lit    = "0" | ( "1" … "9" ) [ [ "_" ] decimal_digits ] .
binary_lit     = "0" ( "b" | "B" ) [ "_" ] binary_digits .
octal_lit      = "0" ( "o" | "O" ) [ "_" ] octal_digits .
hex_lit        = "0" ( "x" | "X" ) [ "_" ] hex_digits .

decimal_digits = decimal_digit { [ "_" ] decimal_digit } .
binary_digits  = binary_digit { [ "_" ] binary_digit } .
octal_digits   = octal_digit { [ "_" ] octal_digit } .
hex_digits     = hex_digit { [ "_" ] hex_digit } .
```

```
42
1_000_000
0b1010
0o600
0xBadFace

_42         // an identifier, not an integer literal
0600        // invalid: use 0o600 for octal
42_         // invalid: _ must separate successive digits
```

## Floating-point literals

A floating-point literal is a decimal representation of a floating-point value. It consists of an integer part, a decimal point, a fractional part, and an exponent part (`e` or `E` followed by an optional sign and decimal digits). One of the integer part or the fractional part may be elided; one of the decimal point or the exponent part may be elided.

A `.` immediately followed by another `.` is never part of a numeric literal: `0..10` is the three tokens `0`, `..`, `10`.

```
float_lit        = decimal_digits "." [ decimal_digits ] [ decimal_exponent ] |
                   decimal_digits decimal_exponent |
                   "." decimal_digits [ decimal_exponent ] .
decimal_exponent = ( "e" | "E" ) [ "+" | "-" ] decimal_digits .
```

```
0.
72.40
2.71828
6.67428e-11
1E6
.25
1_000.5
```

## String literals

A string literal represents a string value. There are two forms: raw string literals and interpreted string literals.

Raw string literals are character sequences between back quotes, as in `` `foo` ``. Within the quotes, any character may appear except back quote; backslashes have no special meaning and the string may contain newlines. Carriage returns inside raw string literals are discarded.

Interpreted string literals are character sequences between double quotes, as in `"bar"`. Within the quotes, any character may appear except newline and unescaped double quote. Interpreted string literals may contain [interpolations](#string-interpolation) of the form `${expression}`. Backslash escapes represent special characters:

```
\a   U+0007 alert or bell
\b   U+0008 backspace
\f   U+000C form feed
\n   U+000A newline
\r   U+000D carriage return
\t   U+0009 horizontal tab
\v   U+000B vertical tab
\\   U+005C backslash
\"   U+0022 double quote
\$   U+0024 dollar sign, to write a literal "${"
\xhh        a single byte with hexadecimal value hh
\uhhhh      the UTF-8 encoding of the code point U+hhhh
\Uhhhhhhhh  the UTF-8 encoding of the code point U+hhhhhhhh
```

Code points given with `\u` and `\U` must be valid Unicode code points (not surrogate halves, not above U+10FFFF). Any other character following a backslash is illegal.

```
string_lit             = raw_string_lit | interpreted_string_lit .
raw_string_lit         = "`" { unicode_char | newline } "`" .
interpreted_string_lit = `"` { unicode_char | escape | interpolation } `"` .
interpolation          = "${" Expression "}" .
escape                 = `\` ( "a" | "b" | "f" | "n" | "r" | "t" | "v" | `\` | `"` | "$" ) |
                         `\` "x" hex_digit hex_digit |
                         `\` "u" hex_digit hex_digit hex_digit hex_digit |
                         `\` "U" hex_digit hex_digit hex_digit hex_digit
                                 hex_digit hex_digit hex_digit hex_digit .
```

```
`raw\n string` // contains a backslash and an n
"Hello, world!\n"
"日本語"
"\u65e5本\U00008a9e"
"\xff" // a single byte 0xFF
```

# The typing model

Every Loch value carries its type at run time. In addition, the program text may contain *type annotations*, and the checker may *infer* types from the code. Before a program runs, the checker computes a *static type* for every variable and expression:

- where an annotation is given, the static type is the annotated type;
- where no annotation is given but the type can be inferred, as in `var n = 42`, the static type is the inferred type;
- otherwise, the static type is `any`, the *dynamic type*.

Operations on values whose static type is known are verified at check time: calling a method that does not exist, passing a `string` where an `int` is expected, or using a value that may be `nil`, are errors reported before execution, and the program does not run.

Operations on values of static type `any` are allowed by the checker and verified at run time. If such an operation is not valid for the actual value, a [`TypeError` or `NilError`](#run-time-errors) exception is thrown.

```
fn add(a int, b int) int { return a + b } // fully typed: checked before execution
fn join(a, b) { return a + b }            // a and b are dynamic: checked at run time

add(1, "two")  // check-time error
join(1, "two") // TypeError at run time: cannot add int and string
join("a", "b") // "ab"
```

## Boundaries between dynamic and typed code

A value of static type `any` may be used wherever a value of a more specific type is expected: assigned to a typed variable, passed to a typed parameter, returned from a function with a typed result, stored in a field, in an array or in a map. At that point, the run time checks that the value *conforms* to the expected type, and throws a `TypeError` if it does not. In this way a typed variable always holds a value of its type, even when that value comes from dynamic code.

```
var x = parse_something() // x has static type any
var n int = x             // checked at run time: x must hold an int
```

A number is converted to a wider type, as in any assignment: an `int` held by a value of type `any` can be assigned to a `float` variable, but not to a `byte` one, whatever its value.

The check is *shallow*: it looks at the run-time type of the value, without inspecting its elements. An array created as `[]any` does not conform to `[]int`, even if it currently contains only integers; use a [conversion](#conversions) such as `[]int(x)` to convert it element by element.

## Strict mode

A program checked in *strict mode* (`loch check --strict`, `loch run --strict`) must not rely on implicit dynamic typing. In strict mode it is an error to:

- declare a function parameter without a type;
- omit the result type of a function that returns values, or that produces them with `yield`;
- declare a variable with neither a type nor an initial value, or whose only initial value is `nil`;
- pass to a [generic function](#type-arguments) a function literal that does not declare its result, if a type argument is inferred from it.

The type `any` may still be used explicitly. A program in which no expression has static type `any` cannot encounter `NilError` exceptions at run time, nor `TypeError` exceptions, apart from those of a few operations that depend on the value, such as a shift by a negative count.

# Variables

A variable is a storage location holding a value. A variable is introduced by a [variable declaration](#variable-declarations), a function parameter, or an iteration variable; the elements of arrays, the fields of structs and the entries of maps act like variables too.

The static type of a variable is the type given in its declaration, the type of its initial value if no type is given, or `any` if neither is given. A variable of type `any` may hold any value, including `nil`, and the type of the value it holds may change over time.

```
var x any = 42 // static type any, currently holding an int
x = "hello"    // now holding a string
var y          // static type any, value nil
var z = 42     // static type int, inferred
var name string = "ada"
var age ?int = nil // optional: may hold nil
```

## Initialization

A variable of static type `any` that is declared without an initial value holds `nil`.

A variable of any other type must hold a value of its type before it is used; Loch has no implicit "zero values":

- a module-level variable with a type must be declared with an initial value;
- a local variable may be declared with a type and without an initial value, but then it must be *definitely assigned* before each use: on every execution path leading to a use, the variable must have been assigned. The checker verifies this before execution. A variable used in a function literal must be assigned before the literal is evaluated.

```
fn sign(x int) string {
  var s string
  if x < 0 {
    s = "negative"
  } else {
    s = "non-negative"
  }
  return s // ok: s is assigned on both paths
}
```

# Types

A type determines a set of values together with the operations and methods that apply to them. Types are denoted by a type name, possibly with type arguments, or by a type literal that composes a type from other types.

```
Type      = UnionTerm { "|" UnionTerm } .
UnionTerm = TypeName [ TypeArgs ] | TypeLit | "(" Type ")" .
TypeName  = identifier | QualifiedIdent .
TypeArgs  = "[" Type { "," Type } [ "," ] "]" .
TypeLit   = ArrayType | MapType | StructType | FunctionType | InterfaceType |
            EnumType | OptionalType .
```

The predeclared types are `any`, `bool`, `int`, `float`, `byte`, `string`, `object`, `error` and the generic `iter`, `task` and `channel`. The names `comparable`, `hashable`, `ordered` and `number` are also predeclared, but they are not types: they are [constraints](#constraints) of type parameters. Other types are introduced with [type declarations](#type-declarations).

Values of type `bool`, `int`, `float`, `byte` and `string`, and of enum types, are *values*: assigning or passing them copies them. Values of array, map, struct, task, channel, function and iterator types are *references* to an underlying object: assigning or passing them does not copy the object, and every reference observes the changes made through the others. Loch has no pointers.

## Boolean type

`bool` represents the truth values denoted by the predeclared identifiers `true` and `false`.

## Numeric types

Type | Description
--- | ---
`int` | A signed 64-bit integer (-9,223,372,036,854,775,808 to 9,223,372,036,854,775,807).
`float` | An IEEE 754 64-bit floating-point number.
`byte` | An unsigned 8-bit integer (0 to 255), used mainly for binary data.

Integer literals have type `int` by default, and floating-point literals have type `float`. A literal can also be used directly where another numeric type is expected, provided its value is representable: `var b byte = 200` is valid, `var b byte = 300` is not.

Numeric values are implicitly converted to a wider type when needed: `byte` to `int` or `float`, and `int` to `float`. When the operands of an arithmetic or comparison operator have different numeric types, the narrower one is converted to the wider one first. All other conversions are [explicit](#conversions).

```
var i = 10    // int
var f = 2.5   // float
var r = i * f // float: i is converted to float
var b byte = 255
var c = b + 1    // int: b is converted to int
var n int = 2.5  // illegal: float does not convert implicitly to int
var m = int(2.5) // 2
```

Integer arithmetic wraps around on overflow, using two's complement for `int` and modulo 256 for `byte`.

## String type

A string is an immutable sequence of bytes, by convention the UTF-8 encoding of a text.

- `s.length` is the number of bytes, of type `int`.
- `s[i]` is the byte at index `i`, of type `byte`; it cannot be assigned to.
- `s[lo:hi]` is the substring of the bytes from `lo` to `hi - 1`.
- Strings are compared byte by byte and concatenated with `+`.
- `for c in s` iterates over the *characters* (Unicode code points) of the string, each given as a one-character `string`; `for i, c in s` also gives the byte index at which each character starts.

```
var s = "héllo"
s.length                     // 6: "é" takes two bytes
s[0]                         // 104, the byte 'h'
s[1:3]                       // "é"
for c in s { print(c, " ") } // h é l l o
```

More operations on strings are provided by the standard module `std/strings`.

## Array types

An array `[]T` is a growable, ordered sequence of elements of type `T`, indexed by integers from `0` to `length - 1`.

```
ArrayType   = "[" "]" ElementType .
ElementType = Type .
```

```
var my_array = [1, 2, 3, 4, 5] // []int
my_array[0]                    // 1
my_array.length                // 5
my_array.push(6)
my_array.length // 6

var bytes []byte = [1, 2, 3]
var empty []string = []
var mixed = [1, "two", 3.0] // []any
```

Indexing outside the valid range throws an `IndexError`; to read an element that may be missing, use `get`, as in `names.get(0) ?? "nobody"`. An array remembers its element type at run time: an array of type `[]int` only accepts `int` elements, even when it is used from dynamic code.

Member | Description
--- | ---
`a.length` | The number of elements, of type `int`.
`a.get(i int) ?T` | The element at index `i`, or `nil` if the index is outside the valid range.
`a.push(v ...T)` | Appends the values `v` at the end.
`a.pop() T` | Removes and returns the last element; throws an `IndexError` if the array is empty.
`a.insert(i int, v T)` | Inserts `v` at index `i`, shifting the following elements.
`a.remove(i int) T` | Removes and returns the element at index `i`.
`a.clear()` | Removes all elements.

## Map types and objects

A map `map[K]V` is a collection of entries, each associating a unique key of type `K` with a value of type `V`. Maps remember the order in which keys were first inserted, and iterate in that order.

```
MapType = "map" "[" KeyType "]" ElementType .
KeyType = Type .
```

The key type must be `bool`, a numeric type, `string`, an enum type, a struct type (compared by identity, and without the metamethods [`__eq` and `__compare`](#metamethods)), a [union](#union-types) of these types, a [type parameter](#constraints) that can only stand for these types, or `any` (in which case keys are checked at run time). A floating-point NaN cannot be used as a key.

```
var ages map[string]int = {"ada": 36, "alan": 41}

ages["ada"]   // 36, of type ?int
ages["grace"] // nil: no such key
ages["grace"] = 85
ages.length // 3
ages.delete("alan")
```

Reading `m[k]` yields a value of the [optional type](#optional-types) `?V`, which is `nil` if `k` is not present. Assigning `m[k] = v` inserts or replaces the entry.

Member | Description
--- | ---
`m.length` | The number of entries, of type `int`.
`m.get(k K) ?V` | The value for key `k`, or `nil`. Same as `m[k]`.
`m.set(k K, v V)` | Stores `v` under `k`. Same as `m[k] = v`.
`m.has(k K) bool` | Reports whether `k` is present.
`m.delete(k K)` | Removes `k`, if present.
`m.keys() []K` | A new array with the keys, in insertion order.
`m.values() []V` | A new array with the values, in insertion order.
`m.clear()` | Removes all entries.

### Objects

The predeclared type `object` is an alias for `map[string]any`: a map from names to values of any type. Objects are Loch's *dynamic objects*, the equivalent of JavaScript objects and Lua tables. They are written with map literals whose keys are plain names, and, in addition to indexing, their entries can be accessed with the dot notation:

```
var user = {name: "ada", age: 36} // object
user.name                         // "ada", same as user["name"]
user.email = "ada@example.com"    // adds a new entry
user.phone                        // nil: no such entry
for key, value in user { println(key, value) }
```

The dot notation is available on values of static type `object` and, at run time, on values of static type `any` that hold an object. On other maps, entries are accessed only with `m[k]`. The members listed above, such as `length` and `keys`, take precedence over the entries with the same name and cannot be assigned to with the dot notation: use `user["length"]` for the entry.

Objects are the natural representation of data whose shape is not known in advance, such as decoded JSON. Data with a known shape is better represented by [structs](#struct-types), which are checked; an object can be converted into a struct with a [conversion](#conversions) such as `User(obj)`, which verifies its entries.

## Struct types

A struct is a value with a fixed set of named, typed *fields*. Struct types are declared once, and their values are created with [struct literals](#struct-literals).

```
StructType    = "struct" "{" { FieldDecl ";" } "}" .
FieldDecl     = MemberName { "," MemberName } Type | EmbeddedField .
EmbeddedField = TypeName [ TypeArgs ] .
```

```
type Point struct {
  x, y float
}

type User struct {
  name string
  age int
  email ?string
  extra any
}

var p = Point{x: 1, y: 2}
p.x = 10
p.z = 3 // check-time error: Point has no field z
```

Every field must have a type, which may be `any`. A struct literal must give a value to every field, except those of type `any` or of an optional type, which are `nil` if omitted. Accessing a field that does not exist is an error at check time, or a `TypeError` at run time if the struct is used through a value of type `any`.

Structs are reference types: assigning or passing a struct does not copy it, so a function that receives a struct can modify it. Use [`clone`](#built-in-functions) to obtain a copy. Two struct values are equal only if they are the same object.

A struct type may refer to itself through a field of optional type (or an array or map), but it cannot directly contain itself, because it would be impossible to create a value of that type:

```
type Node struct {
  value int
  next ?Node // nil at the end of the list
}
```

A field declared with only a type name is an *embedded field*. The fields and methods of an embedded field are *promoted*: they can be accessed as if they belonged to the enclosing struct, unless the enclosing struct declares a field or method with the same name. If several embedded types have a member with the same name, the one with the fewest levels of embedding is used, and at the same level the one embedded first. In a struct literal, an embedded field is initialized using its type name as the field name.

```
type Animal struct { name string }
fn (a Animal) describe() string { return "I am " + a.name }

type Dog struct {
  Animal
  breed string
}

var d = Dog{Animal: Animal{name: "rex"}, breed: "beagle"}
d.name       // "rex", promoted from Animal
d.describe() // "I am rex"
```

## Function types

A function type denotes the set of functions with the given parameter and result types.

```
FunctionType  = "fn" Signature .
Signature     = Parameters [ Result ] .
Result        = Type | "(" Type { "," Type } [ "," ] ")" .
Parameters    = "(" [ ParameterList [ "," ] ] ")" .
ParameterList = ParameterDecl { "," ParameterDecl } .
ParameterDecl = [ IdentifierList ] [ "..." ] [ Type ] .
```

```
fn()
fn(int, int) int
fn(string) (int, bool)
fn(prefix string, values ...int)
```

`fn` represents a callable block of code that can take parameters and return values. In a function declaration or function literal every parameter has a name; a type applies to all the names immediately preceding it, as in `a, b int`. A parameter without a type has type `any`. In a function type without names, each entry denotes a type.

A function may return several results, listed in parentheses. If the result is omitted, the function returns nothing, unless its body contains a `return` statement with values, in which case the result type is `any` (one result). Such a function returns `nil` if it ends without executing a `return` statement with values.

The final parameter may have a type prefixed with `...`: the function is then *variadic* and accepts any number of arguments for that parameter, which inside the function is an array of type `[]T`. A variadic parameter without a type, as in `fn log(args...)`, has type `[]any`.

Function values are [closures](#function-literals). Function values are not comparable.

Two function types are identical only if all their parameter and result types are. In particular, a function declared without types, as `fn double(x) { … }`, has type `fn(any) any`, and cannot be used where a `fn(int) int` is expected: its types must be declared, or it can be wrapped in a [function literal](#function-literals), which takes the types it does not declare from the context.

## Interface types

An interface type specifies a set of methods. A value of any type whose [method set](#methods) includes those methods *implements* the interface and can be assigned to a variable of the interface type. Implementation is implicit: no declaration is needed.

```
InterfaceType = "interface" "{" { InterfaceElem ";" } "}" .
InterfaceElem = MethodName Signature | TypeName [ TypeArgs ] .
MethodName    = identifier .
```

```
type Shape interface {
  area() float
  perimeter() float
}
```

An interface may embed other interfaces by naming them; its method set is then the union of the method sets. Calling a method on a value of interface type calls the method of the value's actual type. To recover the actual type, use a [type assertion](#type-assertions) or a [type switch](#type-switches).

The predeclared interface `error` is implemented by every value that represents an error:

```
type error interface {
  message() string
}
```

## Enum types

An enum type defines a set of named values, called *enumerators*.

```
EnumType   = "enum" "{" EnumMember { "," EnumMember } [ "," ] "}" .
EnumMember = identifier [ "=" [ "-" ] int_lit ] .
```

```
type Color enum { Red, Green, Blue }

type Status enum {
  Ok = 200,
  NotFound = 404,
  Internal = 500,
}
```

Enumerators are referred to through their type, as in `Color.Red`. Each enumerator has an integer value: the first is `0` unless given explicitly, and each following enumerator without an explicit value is one greater than the previous one. Values must be strictly increasing. Enum values are comparable and ordered; they can be converted to and from `int`, and from a string that contains the enumerator's name, which is also what [`tostring`](#built-in-functions) yields.

```
var c = Color.Green
int(c)       // 1
Color(2)     // Color.Blue
tostring(c)  // "Green"
Color("Red") // Color.Red
```

## Task types

A task is a function call that runs concurrently with the rest of the program. Tasks are created by [`spawn`](#spawn-expressions), and their types are written with the predeclared generic type `task`: `task[T]` is a task whose function returns a value of type `T`, `task[T, U]` one whose function returns two results, and so on. `task`, without type arguments, is a task whose function returns no result. Like that of an array, the type of a task is fixed when it is created: a `task[any]` is not a `task[int]`, whatever its result is.

The operations on tasks are described in [Concurrency](#tasks).

## Channel types

A channel lets [tasks](#tasks) communicate by sending and receiving values of a given element type. Channel types are written with the predeclared generic type `channel`: `channel[T]` is a channel with elements of type `T`.

A channel is created by calling its type like a function: `channel[T]()` creates an unbuffered channel, and `channel[T](capacity)` a channel with a buffer for `capacity` values, an `int`. The element type cannot be omitted; use `channel[any]` for a channel of values of any type. A negative capacity throws a `ChannelError`. Like that of an array, the type of the elements is fixed: a `channel[int]` is not a `channel[any]`.

```
var ch = channel[int]()      // unbuffered
var jobs = channel[Job](100) // buffered, capacity 100
```

The operations on channels are described in [Concurrency](#channels).

## Iterator types

An iterator produces a sequence of values on demand. Iterator types are written with the predeclared generic type `iter`: `iter[T]` produces single values of type `T`, `iter[K, V]` produces pairs. Iterators are created by calling [iterator functions](#iterator-functions) and consumed by [`for` statements](#for-statements) or by the built-in function [`next`](#built-in-functions). An iterator can be consumed only once.

Member | Description
--- | ---
`it.close()` | Ends the iteration, as described in [Iterator functions](#iterator-functions). If the iterator is already over, it does nothing.

## Optional types

Apart from `any`, no type includes the value `nil`. The *optional type* `?T` contains all the values of `T` plus `nil`, which represents the absence of a value.

```
OptionalType = "?" UnionTerm .
```

A value of type `T` can be used where a `?T` is expected, but not the reverse: before a `?T` can be used as a `T`, the program must make sure it is not `nil`, either with a check that [narrows](#narrowing) its type or with the [`??` operator](#the--operator). To access a member only if the value is not `nil`, use an [optional chain](#optional-chains).

```
fn find(users []User, name string) ?User {
  for u in users {
    if u.name == name { return u }
  }
  return nil
}

var u = find(users, "ada") // ?User
u.name                     // check-time error: u may be nil
if u != nil {
  println(u.name) // ok: here u is a User
}
println((u ?? guest).name) // ok
println(u?.name)           // ok: it can print nil
```

### Narrowing

When the checker can prove that a variable or parameter of type `?T` is not `nil` at some point of the program, the variable has type `T` at that point. This is called *narrowing*. A variable `x` of type `?T` is narrowed:

- in the block of `if x != nil { … }`, and in the `else` block of `if x == nil { … } else { … }`;
- in the same way, in the branches of an [if expression](#if-expressions);
- in the right operand of `x != nil && …` and of `x == nil || …`;
- in the body of `for x != nil { … }`;
- after an `if x == nil { … }` whose block always ends with `return`, `throw`, `break` or `continue`;
- after a loop `for x == nil { … }` that is not left with `break`;
- in the cases of a `switch` that follow `case x == nil` or, in a `switch x`, `case nil`;
- after an assignment, or a declaration, that gives it a value that is not `nil`.

A [type test](#type-tests) narrows a variable of any type that it accepts, with the same rules. Where `x is T` is true, `x` has type `T`; more precisely:

- if the type of `x` is a union, `x` has the type of the members that are included in `T`;
- if both types are interfaces, `x` has the methods of both.

Where it is false, a union loses the members included in `T`, while the other types do not change. When no member remains, the execution cannot get there: a function with results can end after having tested all of them, as with a [type switch](#type-switches).

```
fn size(x ?(int | string | []int)) int {
  if x == nil { return 0 }
  if !(x is int) { return x.length } // x is a string | []int
  return x                           // x is an int
}
```

Where several paths of execution meet, as after an `if` statement, the variable is narrowed only if it is on all of them; a variable of union type can then have any of the types that it has on each path. Narrowing ends when the variable is assigned: only the fact that it is not `nil` remains, if the new value cannot be. It does not extend into function literals.

Narrowing does not apply if some other function could change the variable between the check and the use. In the function that declares the variable (or, for a module variable, at the top level of the module), this is the case if the variable is assigned in another function; in the other functions, if the variable is assigned anywhere after its declaration.

```
var current ?User = nil
fn login(u User) { current = u }

fn show() {
  if current != nil { println(current.name) } // check-time error: current may be nil
  var user = current
  if user != nil { println(user.name) } // ok
}
```

Narrowing does not apply to struct fields, array elements or map entries, which other code could change between the check and the use: copy them into a local variable first.

```
fn greet(name ?string) {
  if name == nil {
    println("hello, stranger")
    return
  }
  println("hello, ${name}") // name is a string here
}

if next := node.next; next != nil {
  visit(next)
}
```

## Union types

The *union type* `A | B` contains all the values of `A` and all the values of `B`, which are its *members*. The order of the members does not matter, repeated members count once, and a union inside a union is flattened.

```
fn show(x float | string) string {
  switch v := x.(type) {
    case float: return "number ${v}"
    case string: return "text " + v
  }
}

show(2.5)  // "number 2.5"
show(1)    // "number 1": 1 is converted to float
show(true) // check-time error: a bool is neither a float nor a string
```

The `|` binds less tightly than the other type operators: `[]int | string` is an array or a string, while an array of both is written `[](int | string)`. The result type of a function type extends as far as possible: `fn() int | string` returns a union.

A member cannot be `any` or an optional type. A union that also contains `nil` is written `?(A | B)`; `A | B | nil` is a check-time error.

A union type is only a static type: at run time, each value has its actual type, which is the one returned by [`typeof`](#built-in-functions). For this reason, a [type declaration](#type-declarations) cannot create a new type from a union, and `type Id int | string` is a check-time error. To give a name to a union, use an alias: `alias Id = int | string`.

A value of a type that is a member of the union is assigned to it unchanged. Any other value must be assignable to a member, and a number is converted to the narrowest member that accepts it: a `byte` assigned to `int | float` becomes an `int`. In the other direction, a union can be assigned to a type if all its members can.

A literal is treated as a value of the type that it would have without a context, if that can be assigned to the union. Otherwise, it takes the type of the only member that allows it. If there are several, this is a check-time error, and a [conversion](#conversions) must specify the type:

```
type Meters float
type Feet float

var a float | string = 1        // a float
var b Meters | string = 1       // a Meters
var c Meters | Feet = 1         // check-time error: it could be either
var d Meters | Feet = Feet(1)   // ok
var e []int | []string = [1, 2] // a []int
var f []int | []string = []     // check-time error: it could be either
var g []int | string = []       // a []int
```

Only the following operations are possible on a value of union type:

- selecting a field, method or built-in member that all the members have, with the same type: `length` for a `string | []int`. A field can also be assigned;
- the comparisons `==` and `!=`, and those made by the cases of a [`switch`](#switch-statements), if at least one member can be compared with the other operand;
- a [conversion](#conversions) `T(x)`, if every member can be converted to `T`;
- [string interpolation](#string-interpolation), and passing the value to functions that accept it;
- [type assertions](#type-assertions) and [type switches](#type-switches), which recover the actual type.

In particular, arithmetic is not defined, not even for `int | float`: use `float(x)`.

A union is never inferred from the values: `[1, "a"]` has type `[]any`. In an expression, `|` is the bitwise operator, so a conversion to a union requires a name, as in `Id(x)`; it accepts the same values as an assignment, and gives the same result. Only a type argument can be written as in `channel[int | string]()`.

## The dynamic type any

`any` is the type of values whose type is not known at check time. Any value, including `nil`, can be assigned to a variable of type `any`, and a value of type `any` can be used in any operation: field access, indexing, calls, arithmetic, iteration. These operations are resolved at run time according to the actual value, and throw a `TypeError` if they are not valid for it, or a `NilError` if the value is `nil`.

```
var data any = json.decode(text)
println(data.users[0].name) // checked at run time
```

The built-in function [`typeof`](#built-in-functions) returns the name of the actual type of a value.

## Generics

Functions, types and aliases can have *type parameters*, listed in square brackets after the name. They stand for types that are chosen at each use, the *type arguments*.

```
TypeParameters = "[" TypeParamDecl { "," TypeParamDecl } [ "," ] "]" .
TypeParamDecl  = IdentifierList Constraint .
Constraint     = Type | "comparable" | "hashable" | "ordered" | "number" .
```

```
fn max_of[T ordered](a T, b T) T {
  if a > b { return a }
  return b
}

type Stack[T any] struct {
  items []T
}

fn (s Stack[T]) push(v T) { s.items.push(v) }

var s = Stack[string]{items: []}
var m = max_of(3, 7) // T is inferred as int
var f = max_of[float](1, 2.5)
```

Only declarations at the top level of a module can have type parameters. A type declared inside a generic function cannot mention those of the function, except in an alias.

A generic type or function with its type arguments is an *instance*. Instances are real types, also at run time: `typeof(s)` is `"Stack[string]"`, and a value of type `any` that holds a `Stack[string]` cannot be assigned to a variable of type `Stack[int]`. Two instances are the same type only if their type arguments are identical, and there is no conversion between different ones: a `Stack[int]` is not a `Stack[any]`, just as a `[]int` is not a `[]any`.

### Constraints

Each type parameter has a *constraint*, which specifies the types that it can stand for, and therefore what can be done with its values:

Constraint | Type arguments | Operations on the values
--- | --- | ---
`any` | all | only those possible with every type, listed below
`comparable` | the types that support `==`: all but functions | `==`, `!=`
`hashable` | the types that can be the [key of a map](#map-types-and-objects), which excludes those with `__eq` or `__compare` | `==`, `!=`; `T` can be the type of the keys of a map
`ordered` | numeric types, `string`, enum types, and the types with the metamethod [`__compare`](#metamethods) | `==`, `!=`, `<`, `<=`, `>`, `>=`, `min` and `max`
`number` | numeric types | those of `ordered` and `hashable`, `+`, `-`, `*`, `/`, `++` and `--`
an interface | the types that implement it | its methods
a union | exactly its members | those that all the members allow, as explained below

`comparable`, `hashable`, `ordered` and `number` are not types, and can only be used as constraints. `ordered` and `number` also include the types declared from the predeclared ones, such as `type Meters float`. No other type can be a constraint.

The body of a generic function is checked only once, where it is declared, and it can only use what the constraint guarantees. Mistakes are thus reported in the function, and not in the calls:

```
fn sum[T number](list []T) T {
  var total T = 0
  for x in list { total += x }
  return total
}

fn add[T any](a T, b T) T {
  return a + b // check-time error: not every type has a sum
}
```

The values of type `T` can always be assigned to variables of type `T`, `?T` and `any`, passed to functions that accept them, interpolated in strings, and examined with [type assertions](#type-assertions) and [type switches](#type-switches). In addition:

- All the values of type `T` have the same type. For this reason, unlike on values of [union type](#union-types), arithmetic is possible if the constraint is a union and every member supports the operator with operands of its own type, giving a result of that type: with `T int | string`, `a + b` is a `T`. This does not extend to a `T` and an `int`.
- A literal can be used as a `T` if every type allowed by the constraint can represent it: with `T number`, `0` and `100` are valid, but `2.5` is not, because `T` could be `int`, and neither is `300`, because it could be `byte`.
- A [conversion](#conversions) from or to `T` is possible if the constraint is `number` or a union, and it is possible for every type allowed: `T(x)`, `float(x)`.
- A value of type `T` cannot be compared with `nil`, and `nil` is not a `T`: use the type `?T`. If the type argument is itself optional, `?T` is the same type as `T`.

A constraint can mention the type parameters, including the one that it constrains:

```
type Comparable[T any] interface { compare(other T) int }

fn largest[T Comparable[T]](a T, b T) T {
  if a.compare(b) > 0 { return a }
  return b
}
```

The type `any` satisfies every constraint, as dynamic values can be used in any operation: `max_of[any]` compares its arguments at run time, and throws a `TypeError` if it is not possible.

### Type arguments

The type arguments are written in square brackets, all of them: `Pair[int, string]`. They are always required for types, and for a function that is used as a value, as in `var f = max_of[int]`.

In a function call, instead, they can be omitted, and are then inferred from the arguments. Neither the constraints nor the way in which the result is used are considered.

- If an argument has type `[]int` where the parameter is a `[]T`, `T` is `int`; the same applies to the other types that contain `T`.
- If the parameter is a `T`, and several arguments correspond to it, `T` is the type of the argument to which all the others can be assigned. If there is none, this is a check-time error: `T` is never inferred as a union, nor as an interface that the arguments have in common.
- A numeric literal takes the type found from the other arguments, if it can. In `max_of(Meters(1), 2)`, `T` is `Meters`.
- `nil` and values of type `any` passed to a parameter such as `[]T` say nothing about `T`, which is `any` if the other arguments do not determine it.
- A function literal is considered last, so that its parameters can take the types found from the other arguments. The type of its result, instead, must be declared: otherwise it is `any`, which is an error in [strict mode](#strict-mode).
- If a type parameter cannot be found, as when it only appears in the result, this is a check-time error.

```
fn map_all[T, U any](list []T, f fn(T) U) []U {
  var result []U = []
  for x in list { result.push(f(x)) }
  return result
}

fn pick[T any](a T, b T) T { return a }

map_all(["a", "bc"], fn (s) int { return s.length }) // T is string, U is int
["a", "bc"].map_all(fn (s) int { return s.length })  // the same
pick(1, 2.5)                                         // T is float
pick(circle, square)                                 // check-time error
pick[Shape](circle, square)                          // ok
```

A call with [uniform function call syntax](#uniform-function-call-syntax) always infers the type arguments: to write them, use the ordinary syntax. This also applies if the type of `x` in `x.f(…)` is `any`: the type parameters that only `x` could determine are `any`, whatever it contains at run time. A function with a parameter `[]T` then requires a `[]any`, and throws a `TypeError` if `x` holds a `[]int`: in this case, convert it first, as in `[]int(x).f(…)`.

### Recursive generic types

A generic type can refer to itself, as in `type Tree[T ordered] struct { left, right ?Tree[T] }`. It is a check-time error if completing an instance requires a larger one, without end:

```
type Node[T any] struct { next ?Node[[]T] } // check-time error: Node[int] needs
                                            // Node[[]int], which needs Node[[][]int], ...
```

A generic function, instead, can call itself with larger types, because the instances are created when they are needed.

## Assignability

A value `x` of static type `V` can be assigned to a variable of type `T` (and, in the same way, passed as an argument or returned as a result) if:

1. `V` and `T` are identical;
2. `T` is `any`;
3. `x` is `nil` and `T` is an optional type;
4. `x` is a numeric literal representable in `T`, or `V` [converts implicitly](#numeric-types) to `T`;
5. `T` is an interface type and `V` implements it;
6. `T` is `?U` and `x` is assignable to `U`, or `V` is `?W` and `W` is assignable to `U`;
7. `T` is a [union](#union-types) and `x` is assignable to one of its members;
8. `V` is a union and all its members are assignable to `T`;
9. `V` is a [type parameter](#generics) whose constraint is an interface or a union, and a value of that type can be assigned to `T`;
10. `V` is `any`: the assignment is allowed, and the value is [checked at run time](#boundaries-between-dynamic-and-typed-code).

Two named types are identical only if they are the same declaration and, for [generic types](#generics), have identical type arguments. Type literals are identical if they have the same structure.

## Comparison

The operators `==` and `!=` compare two values; `<`, `<=`, `>` and `>=` order them.

- Booleans are compared by value.
- Numbers are compared by value, after implicit conversion: `1 == 1.0` is true. Numbers are ordered.
- Strings are compared and ordered byte by byte.
- Enum values are compared and ordered by their integer values.
- Arrays, maps, structs, tasks, channels and iterators are compared by *identity*: they are equal only if they are the same object. Their contents are not compared.
- Optional values are equal if both are `nil`, or if neither is and their values are equal.
- Values of type `any` are equal if their actual values are equal according to the rules above; values of unrelated types are not equal.
- Functions are not comparable. If the static types do not show that both values are functions, as for `any` and for unions, comparing them throws a `TypeError`.

Comparing two values whose static types are unrelated, such as an `int` and a `string`, is a check-time error, because they can never be equal. A value of an interface type can be compared with the values of the types that implement it, and a value of a union type with the values that can be compared with one of its members.

The values of the types that define the [metamethods](#metamethods) `__eq` or `__compare` are compared by calling them, also when their static type is another one, such as `any` or `?T`. The metamethod is called only if both values are of the type that defines it. Comparing a value with `nil` is allowed only for optional types and `any`.

# Modules

A Loch program is made of *modules*. Each source file is a module.

```
SourceFile = { ImportDecl ";" } { TopLevelElem ";" } .
TopLevelElem = [ "export" ] Declaration | Statement .
```

## Imports

An import declaration makes the exported names of another module available in the importing file.

```
ImportDecl = "import" ( ImportSpec | "(" { ImportSpec ";" } ")" ) .
ImportSpec = [ "." | identifier ] string_lit .
```

The import path identifies the module:

- paths beginning with `std/` denote modules of the standard library;
- paths beginning with `./` or `../` denote a file relative to the directory of the importing file, with the `.loch` extension omitted. In the interactive session, they are relative to the current directory.

The imported module is bound to a name, by default the last element of its path, through which its exported names are accessed. An explicit name may be given instead, and must be if the last element is not a valid identifier, as in `import utils "./my-utils"`. With a period `.` instead of a name, the exported names are imported directly into the file, without qualification. The names that the file itself declares at its top level, and those that it gives to other modules, have the precedence: in the whole file, they hide the imported ones. This way, a module can export new names without breaking the programs that import it. Two modules imported with a period, instead, must not export the same name, unless the file hides it.

```
import "std/math"   // math.sqrt(2.0)
import m "std/math" // m.sqrt(2.0)
import . "std/math" // sqrt(2.0)
import "./geometry" // geometry.area(shape)
import (
  "std/os"
  "std/json"
)
```

```
QualifiedIdent = identifier "." identifier .
```

Import cycles are not allowed: a module may not import itself, directly or indirectly.

## Exports

The top-level declarations of a module are private to it, unless they are preceded by the keyword `export`.

```
export var version = "1.0"
export type Point struct { x, y float }
export fn distance(a Point, b Point) float { … }
fn helper() { … } // private to this module
```

The fields and methods of a type are accessible wherever its values are, so method declarations cannot be preceded by `export`. Modules that import an exported variable always see its current value, but cannot assign to it; they can, however, modify the object it refers to.

## Module execution

The top level of a module may contain both declarations and statements, as in a Python or Lua script. Types and functions declared at top level are visible throughout the module, also before their declaration; variables are visible from their declaration onwards. The body of a function can also use the module variables declared after the function, provided that it is called when they have already been declared; otherwise the program is terminated with an error, which is not an exception and cannot be caught.

A module is executed the first time it is imported. Its own imports are executed first, in the order in which they appear; then its top-level statements and variable declarations are executed in source order. A module is executed only once, however many times it is imported.

# Declarations

```
Declaration = VarDecl | TypeDecl | AliasDecl | FunctionDecl | MethodDecl .
```

## Variable declarations

A variable declaration creates one or more variables, optionally with a type and an initial value.

```
VarDecl        = "var" ( VarSpec | "(" { VarSpec ";" } ")" ) .
VarSpec        = IdentifierList [ Type ] [ "=" ExpressionList ] .
IdentifierList = identifier { "," identifier } .
ExpressionList = Expression { "," Expression } .
```

```
var i int = 0
var x, y = 1.5, 2.5
var name = "loch"
var anything
var q, r = divmod(7, 2)
var (
  host = "localhost"
  port = 8080
)
```

If a type is given, every initial value must be assignable to it. If no type is given, each variable takes the type of its initial value; a variable with neither a type nor an initial value has type `any` and value `nil`. The [initialization rules](#initialization) apply.

Inside functions and blocks, including the headers of `if`, `for` and `switch` statements, the *short variable declaration* `x := expr` is equivalent to `var x = expr`. Variables at the top level of a module must be declared with `var`. It may redeclare variables already declared in the same block, provided at least one of the variables on the left is new.

```
ShortVarDecl = IdentifierList ":=" ExpressionList .
```

```
i, j := 0, 10
data := load()
```

## Type declarations

A *type declaration* `type A T` creates a new type, distinct from `T` but with the same structure. `T` cannot be a [union](#union-types) or a type parameter. An *alias declaration* `alias A = T` gives another name to the type `T`: the two names denote the same type.

```
TypeDecl  = "type" identifier [ TypeParameters ] Type .
AliasDecl = "alias" identifier [ TypeParameters ] "=" Type .
```

```
alias Bytes = []byte // another name for []byte
alias Table[V any] = map[string]V
type Meters float // a new type, distinct from float
type Tree[T ordered] struct {
  left, right ?Tree[T]
  value T
}
```

## Function declarations

A function declaration binds a name to a function.

```
FunctionDecl = "fn" identifier [ TypeParameters ] Signature [ Block ] .
```

```
fn add(a int, b int) int {
  return a + b
}

fn greet(name) { // name has type any
  println("hello, ${name}")
}

fn divmod(a, b int) (int, int) {
  return a / b, a % b
}
```

If the function declares results, its body must end with a `return` or `throw` statement on every path. A loop without condition that contains no `break` for it never ends, so nothing is required after it; a `switch` covers every path only if it has a `default` clause, or if it is a [type switch](#type-switches) on a union type whose cases include all the members. A `select` always executes one of its cases, so it covers every path even without `default`. A declaration of a function or method without a body declares one implemented by the runtime; it may only appear in modules of the standard library.

## Methods

A *method* is a function associated with a named type, called its *receiver type*. The receiver is declared in an extra parameter list before the method name.

```
MethodDecl = "fn" "(" identifier TypeName [ TypeArgs ] ")" identifier Signature Block .
```

```
type Rect struct { width, height float }

fn (r Rect) area() float {
  return r.width * r.height
}

fn (r Rect) scale(k float) {
  r.width *= k // modifies the caller's struct
  r.height *= k
}

var r = Rect{width: 2, height: 3}
r.scale(2)
r.area() // 24
```

Methods can only be declared at the top level of a module. The receiver type must be a named type declared in the same module, and must not be an interface, optional or union type. Since structs, arrays and maps are references, a method can modify the receiver; for value types, such as `type Meters float`, the receiver is a copy. The *method set* of a type is the set of methods declared for it, plus those promoted from embedded fields.

The receiver of a method of a [generic type](#generics) repeats the names of its type parameters, without their constraints: `fn (s Stack[T]) push(v T)`. A method belongs to all the instances of the type, and cannot be declared for one of them, such as `Stack[int]`. A method has no type parameters of its own: use a function, which can be called in the same way with [uniform function call syntax](#uniform-function-call-syntax).

### Metamethods

A method whose name begins with `__` is a *metamethod*: it lets a type participate in built-in operations, in the manner of Lua metatables. Only the following metamethods may be declared:

Metamethod | Signature | Used by
--- | --- | ---
`__add` `__sub` `__mul` `__div` `__mod` | `(other U) R` | `a + b`, `a - b`, `a * b`, `a / b`, `a % b`, and `a += b`, `a -= b`, …
`__neg` | `() R` | `-a`
`__eq` | `(other T) bool` | `a == b`, `a != b`
`__compare` | `(other T) int` | `a < b`, `a <= b`, `a > b`, `a >= b`, `a == b`, `a != b`
`__index` | `(key K) V` | `a[key]`
`__setindex` | `(key K, value V)` | `a[key] = value`
`__call` | any signature | `a(args)`
`__length` | `() int` | `a.length`
`__iter` | `() iter[…]` | `for … in a`
`__tostring` | `() string` | `tostring(a)`, `print(a)`, `"${a}"`

`T` is the type that declares the metamethod; the other types can be chosen freely. The types that the table fixes can be omitted: in `fn (a Vec2) __eq(b) { … }`, `b` is a `Vec2` and the result is a `bool`. The arguments are converted as in any [call](#calls), so that `v * 2` is possible if `__mul` has a parameter of type `float`. Operands cannot be `nil`.

```
type Vec2 struct { x, y float }

fn (a Vec2) __add(b Vec2) Vec2 { return Vec2{x: a.x + b.x, y: a.y + b.y} }
fn (a Vec2) __tostring() string { return "(${a.x}, ${a.y})" }

println(Vec2{x: 1, y: 2} + Vec2{x: 3, y: 4}) // (4, 6)
```

For a binary operator, the metamethod of the left operand is used; for `+` and `*`, if only the right operand defines it, it is used with the operands swapped: with `fn (a Vec2) __mul(k float) Vec2`, both `v * 2` and `2 * v` are possible. This requires a left operand whose static type tells exactly which values it has, or `any`: not an interface, a union or a type parameter, whose values could have a metamethod of their own. The statements `++` and `--` can only be applied to numbers.

`__compare` returns a negative number if the receiver comes before the other value, zero if they are equal, and a positive number if it comes after. It defines all the comparisons, so that they always agree with each other. `__eq` is for the types whose values can be equal, but have no order: a type can declare only one of the two.

```
type Version struct { major, minor int }

fn (a Version) __compare(b Version) int {
  if a.major != b.major { return a.major - b.major }
  return a.minor - b.minor
}

Version{major: 1, minor: 2} < Version{major: 1, minor: 10} // true
```

The values of a type that declares `__eq` or `__compare` cannot be the keys of a map: keys are compared by identity, and two equal values would be different keys.

A metamethod cannot change the meaning of an operation that the type already has: with `type Meters float`, declaring `__add` is a check-time error. The exceptions are `__tostring`, which can be declared for every type, and the equality of structs, arrays and maps, which without metamethods are compared by identity. Likewise, a type with `__length` cannot have a field or method `length`.

A type only uses the metamethods that it declares, and not those of the types [embedded](#struct-types) in it: otherwise, for example, a struct would be printed as if it were one of its parts. They can still be called by name, like any promoted method.

An interface can require metamethods, and the corresponding operations are then possible on its values. In particular, it can be the [constraint](#constraints) of a type parameter:

```
type Addable[T any] interface { __add(other T) T }

fn total[T Addable[T]](first T, rest []T) T {
  var result = first
  for x in rest { result = result + x }
  return result
}
```

## Iterator functions

A function whose body contains a `yield` statement is an *iterator function*. Its result type, if given, must be an [iterator type](#iterator-types); if omitted, it is `iter[any]`, or `iter[any, any]` if the first `yield` produces a pair, unless the context [requires another type](#function-literals).

Calling an iterator function does not run its body: it returns an iterator. Each time the iterator is advanced, the body runs until the next `yield`, which produces the next value (or pair of values) and suspends the function; when the body ends, the iteration is over. A `return` statement also ends it, and cannot have a value.

```
fn evens(limit int) iter[int] {
  for i in 0..<limit {
    if i % 2 == 0 { yield i }
  }
}

for e in evens(10) { print(e, " ") } // 0 2 4 6 8
```

A function without `yield` whose result is an iterator is an ordinary function, which returns an iterator created by another one.

An iterator can be *closed* before its end. If its body is suspended at a `yield`, it ends there, as if the `yield` were a `return` statement: the calls that it has [deferred](#defer-statements) are executed. If the body has not started, it never will. In this way an iterator function can release the resources that it uses, even if not all the values are needed:

```
fn numbers_in(path string) iter[int] {
  var file = os.open(path)
  defer file.close()
  for line in file.lines() { yield int(line) }
}

for n in numbers_in("data.txt") {
  if n < 0 { break } // the file is closed here
}
```

A `for` statement always closes its iterator, however it ends. An iterator advanced with `next`, instead, is closed only by calling its method `close`: if the program neither closes it nor consumes it to the end, its deferred calls are not executed.

The body of an iterator function is executed by the task that advances the iterator: if it waits for something, that task is suspended. An exception that the body does not catch ends the iteration, and propagates to the statement that was advancing or closing the iterator. While its body is being executed, an iterator cannot be advanced or closed by the body itself, nor by another task while the body waits: this throws an `IteratorError`.

# Expressions

An expression computes a value by applying operators and functions to operands.

## Operands

```
Operand     = Literal | OperandName [ TypeArgs ] | "(" Expression ")" .
Literal     = int_lit | float_lit | string_lit | CompositeLit | FunctionLit .
OperandName = identifier | QualifiedIdent .
```

## Composite literals

Composite literals create new arrays, maps, objects and structs each time they are evaluated.

```
CompositeLit = ArrayLit | MapLit | StructLit .
ArrayLit     = "[" [ ExpressionList [ "," ] ] "]" .
MapLit       = "{" [ KeyValue { "," KeyValue } [ "," ] ] "}" .
KeyValue     = ( MemberName | "[" Expression "]" | Expression ) ":" Expression | identifier .
StructLit    = TypeName [ TypeArgs ] "{" [ FieldValue { "," FieldValue } [ "," ] ] "}" .
FieldValue   = MemberName ":" Expression | identifier .
```

### Array literals

An array literal lists the elements of a new array. Its type is taken from the context, if the literal is assigned to a variable, passed to a parameter or returned as a result of known array type. Otherwise, its element type is the common type of its elements, or `any` if they have different types or there are none. The context may also require a declared type: with `type Names []string`, the literal in `var n Names = ["ada"]` has type `Names`. The same applies to map and function literals.

```
var a = [1, 2, 3]         // []int
var b []float = [1, 2, 3] // []float
var c = [1, "two"]        // []any
var d = []                // []any
```

### Map and object literals

A map literal lists the entries of a new map. A key written as a plain name stands for the string with that name, as in JavaScript: `{name: "ada"}` is the same as `{"name": "ada"}`. To use the value of a variable as a key, enclose it in brackets: `{[key]: value}`. Other keys, such as numbers, are written as expressions. A name alone is both the key and the variable that contains the value: `{name, age: 36}` is the same as `{name: name, age: 36}`.

The type of a map literal is taken from the context, if it is assigned to a variable, passed to a parameter or returned as a result of known map type. Otherwise, it is an [`object`](#objects), and its keys must be strings.

```
var user = {name: "ada", age: 36}             // object
var ages map[string]int = {ada: 36, alan: 41} // map[string]int
var squares map[int]int = {1: 1, 2: 4, 3: 9}
var field = "email"
var entry = {[field]: "ada@example.com"} // { email: … }
```

An expression statement cannot begin with `{`. In the header of an `if`, `for` or `switch`, map literals and [struct literals](#struct-literals) must be enclosed in parentheses, because the brace would otherwise start the block. [Function literals](#function-literals) do not need them: `if f := fn () bool { return true }; f() { … }` is valid.

### Struct literals

A struct literal names the struct type and gives a value to every field, in any order. Fields of type `any` or of an optional type may be omitted, and are then `nil`. A name alone, as in map literals, is both the field and the variable that contains its value.

```
fn point(x int, y int) Point { return Point{x, y} } // the same as Point{x: x, y: y}

var p = Point{x: 1, y: 2}
var u = User{name: "ada", age: 36, email: nil}
var s = Stack[int]{items: []}
```

## String interpolation

An interpreted string literal may contain *interpolations*: an expression enclosed in `${` and `}`. Each time the literal is evaluated, its interpolations are evaluated from left to right, each value is converted to a string as by [`tostring`](#built-in-functions), and the result is inserted in place of the interpolation. The literal has type `string`.

```
var name = "ada"
var items = [1, 2, 3]
println("hello, ${name}!")                 // hello, ada!
println("${items.length} items: ${items}") // 3 items: [1, 2, 3]
println("total: ${price * quantity} EUR")
println("user: ${user.name ?? "anonymous"}") // string literals may be nested
println("cost: \${price}")                   // cost: ${price}
```

The expression may be any expression, including function calls and string literals, but it may not contain newlines. A `$` that is not followed by `{` is an ordinary character. Raw string literals do not support interpolation. To control the formatting of numbers, such as the number of decimal places, use the functions of the module `std/fmt`.

## If expressions

```
IfExpr = "if" [ ShortVarDecl ";" ] Expression Branch "else" ( IfExpr | Branch ) .
Branch = "{" Expression "}" .
```

Where a value is needed, as after `=` or `return`, `if` begins an *if expression*, whose value is that of the branch chosen by the condition. Only that branch is evaluated. Each branch contains only an expression, and there must always be an `else`. At the beginning of a statement, instead, `if` always begins an [if statement](#if-statements).

```
var size = if n < 10 { "small" } else if n < 100 { "medium" } else { "large" }
println("${n} item${if n == 1 { "" } else { "s" }}")
var email = if user := find(users, name); user != nil { user.email } else { "none" }
```

The condition follows the rules of if statements, and can be preceded by a [short variable declaration](#variable-declarations). An if expression is always a whole expression: to use it as an operand, enclose it in parentheses, as in `1 + (if a { 2 } else { 3 })`. This is also necessary in the header of an `if`, `for` or `switch` statement, or of another if expression.

If the context requires a type, it applies to each branch: in `var x float = if a { 1 } else { 2.5 }`, `1` is a `float`. If that type is `any`, each value keeps its own. Otherwise:

- the type is that of the branch to which all the others can be [assigned](#assignability), and the values of the others are converted to it;
- if there is none, this is a check-time error;
- numeric, array, map and function literals take the type of the other branches, if they can: if `names` is a `[]string`, `if a { names } else { [] }` is a `[]string`;
- if a branch can be `nil`, the type is optional: `if a { 1 } else { nil }` is a `?int`.

## Function literals

A function literal is an anonymous function.

```
FunctionLit = "fn" Signature Block .
```

```
fn count(list []int, accept fn(int) bool) int {
  var total = 0
  for x in list { if accept(x) { total++ } }
  return total
}

var square = fn (x float) float { return x * x }
var numbers = [3, 1, 2]
count(numbers, fn (n) { return n > 1 }) // 2
```

When a function literal is used where a function of known type is expected, as in the call to `count` above, its parameters without a type take the types of the expected function, and its result type is inferred likewise. In the example, `n` has type `int`.

Function literals are *closures*: they can use the variables of the enclosing functions, which remain alive as long as the closure does.

```
fn counter() fn() int {
  var n = 0
  return fn () int { n++; return n }
}

var next_id = counter()
next_id() // 1
next_id() // 2
```

## Primary expressions

```
PrimaryExpr   = Operand | Conversion |
                PrimaryExpr Selector | PrimaryExpr Index | PrimaryExpr Slice |
                PrimaryExpr TypeAssertion | PrimaryExpr Arguments |
                PrimaryExpr OptionalLink .

Selector      = "." MemberName .
Index         = "[" Expression "]" .
Slice         = "[" [ Expression ] ":" [ Expression ] "]" .
TypeAssertion = "." "(" Type ")" .
Arguments     = "(" [ ExpressionList [ "..." ] [ "," ] ] ")" .
OptionalLink  = "?." ( MemberName | Index | Slice | Arguments ) .
```

## Selectors

The selector `x.f` denotes, in order of precedence:

1. the field or method `f` of `x`, if the type of `x` has one (including promoted ones);
2. the built-in member `f` of a string, array, map, task or channel, such as `length`, `push` or `wait`;
3. the entry with key `"f"`, if `x` is an [object](#objects);
4. a call with [uniform function call syntax](#uniform-function-call-syntax), if `x.f` is called and a function `f` is in scope.

The choice depends on the static type of `x`. For example, if `x` has an interface type without a method `f`, `x.f()` calls the function `f`, even if the actual type of `x` has a method with that name.

If `x` has static type `any`, rules 1 to 3 are applied at run time to the actual value; rule 4 is decided at check time. If a function `f` is in scope, the function literals passed to `x.f` take from its parameters the types that they do not declare. A selector that matches nothing is a check-time error, or a `TypeError` at run time. A selector on `nil` throws a `NilError`; on a value of optional type, it is a check-time error unless the value has been [narrowed](#narrowing). On a value of [union](#union-types) type, all the members must have `f`, with the same type.

### Uniform function call syntax

If a function `f` is in scope and its first parameter accepts `x`, then `x.f(args)` is equivalent to `f(x, args)`. This lets ordinary functions be chained like methods. Fields and methods take precedence over functions, and so do the entries of an object: `x.f(args)` calls the function `f` only if the object `x` has no entry `f`. A number literal must be in parentheses, as in `(5).double()`, because in `5.` the dot is part of the number.

```
fn double(x int) int { return x * 2 }

var n = 21
n.double()          // double(n)
n.double().double() // double(double(n))

import . "std/strings"
"hello".upper() // upper("hello")
```

Only functions that can be named without a module prefix are considered: to use the functions of a module in this way, import it with `import .`.

## Index and slice expressions

`a[x]` denotes:

- for arrays and strings, the element or byte at integer index `x`; an index outside `0 <= x < a.length` throws an `IndexError`;
- for maps and objects, the value for key `x`, of type `?V`, or `nil` if there is none;
- for a type with an `__index` [metamethod](#metamethods), the result of calling it.

`a[lo:hi]`, for arrays and strings, is a new array or string containing the elements from index `lo` to `hi - 1`. `lo` defaults to `0` and `hi` to `a.length`. Indices outside `0 <= lo <= hi <= a.length` throw an `IndexError`.

```
var a = [1, 2, 3, 4, 5]
a[1:4]      // [2, 3, 4], a new array
a[:2]       // [1, 2]
"hello"[1:] // "ello"
```

## Optional chains

`x?.f` is `nil` if `x` is `nil`, and `x.f` otherwise. The same form exists for the other operations that can follow a value: `x?.[i]` and `x?.[lo:hi]` are like `x[i]` and `x[lo:hi]`, and `x?.(args)` calls the function `x`.

```
type Address struct { city string }
type User struct {
  name string
  address ?Address
  friends []User
}

var user = find("ada")           // ?User
user?.name                       // ?string
user?.address?.city ?? "unknown" // string
user?.friends[0].name.upper()    // ?string
data?.issues?.[0]?.name          // any, if data is any
```

If `x` is `nil`, all that follows is skipped, up to the end of the chain of selectors, indexes, slices and calls, and the value of the whole chain is `nil`: in `user?.friends[0].name.upper()` one `?.` is enough, because only `user` can be `nil`. The arguments that are skipped are not evaluated. Parentheses end a chain: `(user?.name).length` is an error, because `user?.name` may be `nil`. So does a [type assertion](#type-assertions), which is applied to the result: `x?.f.(T)` is the same as `(x?.f).(T)`.

If `x` has type `?T`, the rest of the chain sees a value of type `T`. If the rest has type `R`, the chain has type `?R`, or `R` if it already includes `nil`. If `x` has static type `any`, whether it is `nil` is discovered at run time. If the type of `x` does not include `nil`, `?.` is the same as the ordinary operation.

Only `nil` interrupts a chain. The other errors remain: a member that does not exist, or an index that is out of range, as in `x?.[0]` if `x` is an empty array: in this case, use `x?.get(0)`.

A chain that ends with a call can be used as a [statement](#expression-statements), whatever the number of results. In an expression, instead, the call must return exactly one. A chain with `?.` cannot be assigned to, and cannot be the call of `spawn`, of `defer` or of a case of `select`: use an `if`. It does not [narrow](#narrowing) the type of `x`, not even in a condition such as `x?.f != nil`.

Note the difference between `x?.(y)`, which is a call, and `x.(T)`, which is a type assertion.

## Type assertions

For a value `x` of type `any`, of an interface type, of a [union](#union-types) type or of the type of a [type parameter](#generics), `x.(T)` asserts that `x` holds a value of type `T` (or, if `T` is an interface, of a type implementing it), and yields that value with static type `T`. If the assertion fails, a `TypeError` is thrown. An assertion that can never succeed, because `T` does not implement the interface type of `x`, or no member of its union type can be a `T`, or the constraint of its type parameter excludes it, is a check-time error; the same applies to the cases of a [type switch](#type-switches).

In the form `v, ok := x.(T)`, a failed assertion does not throw: `ok` is `false` and `v` is `nil`, and `v` has type `?T`. To use `v` as a `T`, compare it with `nil`: `ok` is only useful when `T` itself is optional or when the value is not needed.

```
var x any = "hello"
var s = x.(string)  // "hello"
var n, ok = x.(int) // nil, false
```

## Type tests

`x is T` reports whether `x` holds a value of type `T` or, if `T` is an interface, of a type implementing it. It never throws. As in a [type switch](#type-switches), numbers are not converted: if `x` holds an `int`, `x is float` is `false`. `T` can be a union, as in `x is int | string`, or an optional type, which includes `nil`; to know whether a value is `nil`, use `x == nil`.

The rules on the type of `x`, and on the tests that can never succeed, are the same as for [type assertions](#type-assertions). To negate a test, enclose it in parentheses: `!(x is T)`.

If `x` is a variable, the test also determines its type in the code that follows: see [Narrowing](#narrowing).

```
fn describe(x int | string) string {
  if x is int { return "the number ${x + 1}" } // x is an int
  return "the text " + x.upper()               // x is a string
}
```

## Calls

`f(a1, a2, … an)` calls the function `f` with the given arguments, evaluated from left to right. Each argument must be assignable to the corresponding parameter. Arguments are passed by value, but since arrays, maps and structs are references, the function sees the same objects as the caller.

If `g` returns several results, `f(g())` passes them as the arguments of `f`. A variadic function receives its extra arguments as an array; an existing array can be passed in their place by following it with `...`.

```
fn greet(greeting string, names ...string) { … }

greet("hello", "ada", "alan")
var people = ["grace", "barbara"]
greet("hi", people...)
```

Calling a value of type `any` is checked at run time. A value whose type has a `__call` metamethod can be called like a function.

## Operators

```
Expression = UnaryExpr | Expression binary_op Expression | IfExpr .
UnaryExpr  = PrimaryExpr | unary_op UnaryExpr | SpawnExpr .
RangeExpr  = Expression ( ".." | "..<" ) Expression .

binary_op  = "??" | "||" | "&&" | rel_op | add_op | mul_op .
rel_op     = "==" | "!=" | "<" | "<=" | ">" | ">=" | "is" .
add_op     = "+" | "-" | "|" | "^" .
mul_op     = "*" | "/" | "%" | "<<" | ">>" | "&" .
unary_op   = "+" | "-" | "!" | "^" .
```

Unary operators have the highest precedence. Binary operators have the following precedence levels, from highest to lowest; operators of the same level associate from left to right.

```
Precedence    Operator
    6         *  /  %  <<  >>  &
    5         +  -  |  ^
    4         ==  !=  <  <=  >  >=  is
    3         &&
    2         ||
    1         ??
```

The right operand of [`is`](#type-tests) is a type. `x++` and `x--` are statements, not expressions.

### Arithmetic operators

```
+    sum                    numbers, strings (concatenation)
-    difference             numbers
*    product                numbers
/    quotient               numbers
%    remainder              integers

&    bitwise AND            integers
|    bitwise OR             integers
^    bitwise XOR            integers
<<   left shift             integers
>>   right shift            integers
```

Operands of different numeric types are first converted to the wider type. Integer division truncates towards zero; division or remainder by zero throws a `DivisionError`. Floating-point operations follow IEEE 754, so division by zero yields an infinity or NaN. A negative shift count throws a `TypeError`. Unary `-` negates and unary `^` is bitwise complement.

If an operand has a declared numeric type, such as `type Meters float`, the other must have the same type, or a predeclared type that converts implicitly to `float`, the type `Meters` is defined from; the result is a `Meters`. The same applies to comparisons, and to types defined from `string`.

Strings are concatenated with `+`; other values are not converted to strings implicitly. Use [`tostring`](#built-in-functions) or [string interpolation](#string-interpolation) for that.

When an operand has static type `any`, the operation is resolved at run time: numbers, strings and types with metamethods behave as described here, and any other combination throws a `TypeError`.

### Comparison operators

`==`, `!=`, `<`, `<=`, `>`, `>=` compare two operands and yield a `bool`, according to the rules of [Comparison](#comparison).

### Logical operators

`&&` (and), `||` (or) and `!` (not) apply to `bool` values and yield a `bool`. The right operand of `&&` and `||` is evaluated only if needed.

### The ?? operator

`a ?? b` yields `a`, unless `a` is `nil`, in which case it yields `b`. The right operand is evaluated only if needed. If `a` has type `?T` and `b` has type `T`, the result has type `T`.

```
var port = config["port"] ?? 8080
var name = nickname ?? full_name ?? "anonymous"
counts[word] = (counts[word] ?? 0) + 1
```

### Range expressions

`a..b` denotes the integers from `a` to `b` included; `a..<b` the integers from `a` to `b - 1`. Range expressions are not values: they may only appear in [`for … in`](#for-statements) statements and in the cases of [`switch`](#switch-statements) statements.

## Spawn expressions

`spawn f(args)` starts the call `f(args)` in a new [task](#tasks) and yields the task, without waiting for the call to complete.

```
SpawnExpr = "spawn" PrimaryExpr .
```

The operand must be a function or method call. The function and its arguments are evaluated immediately, in the current task; only the call itself is executed in the new one. It does not begin immediately, but when the current task reaches a [scheduling point](#cooperative-scheduling). If the function has static type `any`, so does the task. The operand extends as far as possible: `spawn f().g()` runs the call to `g` in the new task. To call a method of the task itself, use parentheses, as in `(spawn f()).wait()`, or a variable.

## Conversions

A conversion `T(x)` converts the value `x` to the type `T`. If the checker knows that it is not possible, it reports an error; if this is only discovered at run time, the conversion throws a `ConversionError`, whatever the reason.

```
Conversion = Type "(" Expression [ "," ] ")" .
```

The following conversions are possible:

- between numeric types: `int(2.7)` is `2` (truncation towards zero), `byte(300)` is `44` (wrap-around), `float(3)` is `3.0`; a `float` that is out of the range of `int`, or NaN, throws a `ConversionError`;
- between a declared type and the type it is defined from: with `type Meters float`, `Meters(2.5)` and `float(m)`;
- from `string` to `int` or `float`, which parses the text: `int("42")` is `42`; if the text is not a valid number, a `ConversionError` is thrown;
- between `string` and `[]byte`;
- between `int` and an enum type; an integer that matches no enumerator throws a `ConversionError`;
- from `string` to an enum type, with the name of an enumerator; any other text throws a `ConversionError`. For the opposite conversion, use `tostring`;
- from an object (or a value of type `any` holding an object) to a struct type: each field is taken from the entry with the same name and converted to the field's type; if an entry is missing, the field is `nil`. An entry that cannot be converted, or a missing one for a field whose type does not include `nil`, throws a `ConversionError`. Extra entries are ignored;
- from a struct to `object`, which creates a new object with one entry per field;
- from an array to another array type, which creates a new array converting each element: `[]int(x)`;
- from a map to another map type, which creates a new map converting each key and each value: `map[string]int(x)`;
- from a value of type `any` to any type `T`, according to the type that the value has at run time.

If a part of the value cannot be converted, the message of the `ConversionError` begins with the path that leads to it, written as in an expression. For example, if `data` is an array of objects, the conversion `[]User(data)` can throw an error with the message `[41].address.city: cannot convert int to string: use tostring`. There cannot be more than 10,000 arrays, maps and objects inside each other, so a conversion that would follow an object that contains itself fails.

A map literal converted to a map type is created directly with that type, as in `Ages({ada: 36})` with `type Ages map[string]int`.

To obtain the textual representation of any value, use `tostring`.

```
var age = int("36")
var bytes = []byte("hello")
var user = User(json.decode(text))
var plain = object(user)
```

## Order of evaluation

The operands of an expression, the arguments of a call and the values of an assignment are evaluated from left to right.

# Statements

```
Statement  = Declaration | SimpleStmt | Block | IfStmt | SwitchStmt | ForStmt |
             BreakStmt | ContinueStmt | ReturnStmt | ThrowStmt | TryStmt |
             DeferStmt | SelectStmt | YieldStmt | LabeledStmt .
SimpleStmt = ExpressionStmt | IncDecStmt | Assignment | ShortVarDecl .
```

## Blocks and scope

A block is a sequence of statements within braces. Each `if`, `for` and `switch` statement, and each clause of a `switch` or `select`, is also an implicit block.

```
Block = "{" { Statement ";" } "}" .
```

A name declared in a block is visible from its declaration to the end of the block, and may hide a name with the same identifier declared in an enclosing block. Names declared at the top level of a module are visible in the whole module; predeclared names are visible everywhere.

## Expression statements

Function and method calls, including those at the end of an [optional chain](#optional-chains), and [`spawn` expressions](#spawn-expressions) can be used as statements. Their results, if any, are discarded.

```
ExpressionStmt = Expression .
```

## Assignments

```
Assignment = ExpressionList [ add_op | mul_op ] "=" ExpressionList .
IncDecStmt = Expression ( "++" | "--" ) .
```

The left-hand side of an assignment must be a variable, a field `s.f`, an index expression `a[i]` or `m[k]`, an object entry `o.name`, or the blank identifier `_`. The values on the right are all evaluated before any assignment takes place, so `a, b = b, a` exchanges two values.

`x op= y` is equivalent to `x = x op y`, but evaluates `x` only once. `x++` and `x--` add or subtract `1`. If `y` is a numeric literal representable in the type of `x`, it takes that type: if `b` is a `byte`, `b += 1` and `b++` are valid, although `b + 1` is an `int`. Since reading an entry of a map may yield `nil`, `m[k] += 1` is not allowed on a `map[K]int`: write `m[k] = (m[k] ?? 0) + 1`.

## If statements

```
IfStmt = "if" [ SimpleStmt ";" ] Expression Block [ "else" ( IfStmt | Block ) ] .
```

The condition must be a `bool`; if it has static type `any`, it is checked at run time. The condition may be preceded by a simple statement, which is executed first and whose variables are visible in all the branches.

```
if x > max {
  x = max
} else if x < min {
  x = min
}

if user := find(users, name); user != nil {
  println(user.email)
} else {
  println("not found")
}
```

## Switch statements

An expression switch compares a value with a list of cases and executes the first one that matches. Execution never falls through from one case to the next.

```
SwitchStmt = "switch" [ SimpleStmt ";" ] [ Expression ] "{" { CaseClause } "}" .
CaseClause = ( "case" CaseItem { "," CaseItem } | "default" ) ":" { Statement ";" } .
CaseItem   = Expression | RangeExpr .
```

A case matches if the value is equal to one of its expressions, or lies within one of its ranges. The `default` case, if present, is executed when no other case matches. A switch without an expression is equivalent to `switch true`: the first case whose condition is true is executed.

```
switch value {
  case 1: { … }
  case 2, 3: { … }
  default: { … }
}

switch status {
  case 200..299: println("success")
  case 404: println("not found")
  default: println("error")
}

switch {
  case x < 0: return -1
  case x > 0: return 1
  default: return 0
}
```

### Type switches

A type switch compares the actual type of a value of type `any`, of an interface type, of a [union](#union-types) type or of the type of a [type parameter](#generics), also optional, with a list of types.

```
TypeSwitchStmt  = "switch" [ SimpleStmt ";" ] [ identifier ":=" ] PrimaryExpr "." "(" "type" ")"
                  "{" { TypeCaseClause } "}" .
TypeCaseClause  = ( "case" Type { "," Type } | "default" ) ":" { Statement ";" } .
```

In a case that lists a single type, the declared variable has that type. The case `nil` matches a `nil` value. Otherwise, the variable has the type of the value being compared. If that is a union, though, the variable has the union of the types listed in the case or, in the `default` clause, of the members that no other case includes.

A type switch on a union does not have to consider all the members. If it does, including `nil` for an optional union, the `default` clause is not needed to cover every path of a [function with results](#function-declarations). Adding a member to the union then makes the checker report the functions that ignore it. The same applies to a type parameter whose constraint is a union. If its type argument is `any`, though, the value can be of another type: in that case, a switch that relies on this rule throws a `TypeError`.

```
fn describe(x any) string {
  switch v := x.(type) {
    case nil: return "nothing"
    case int: return "the number ${v}"
    case string: return "a string of length ${v.length}"
    case User: return "the user " + v.name
    default: return "a " + typeof(v)
  }
}
```

## For statements

A `for` statement repeats a block. There are four forms.

```
ForStmt   = "for" [ Expression | ForClause | InClause ] Block .
ForClause = [ SimpleStmt ] ";" [ Expression ] ";" [ SimpleStmt ] .
InClause  = IdentifierList "in" ( Expression | RangeExpr ) .
```

```
for { … }                     // forever, until break or return
for x < 100 { x *= 2 }        // while the condition is true
for i := 0; i < 10; i++ { … } // with init, condition and post statements
for item in items { … }       // over the values of an expression
```

The `in` form iterates over:

Expression | One variable | Two variables
--- | --- | ---
range `a..b`, `a..<b` | integer | —
array | element | index, element
string | character (as `string`) | byte index, character
map, object | key | key, value
channel | received value, until the channel is closed | —
iterator `iter[T]` | value | —
iterator `iter[K, V]` | — | first value, second value
type with `__iter` | as its iterator | as its iterator

When the loop ends, for any reason, an iterator is [closed](#iterator-functions): another loop on the same iterator would execute no iteration. To consume an iterator in several parts, use `next`.

The iteration variables are new for each iteration, so closures created in the loop body capture the value of the current iteration. This also applies to the variables declared in the first part of a `for` statement with three parts: each iteration begins with a copy of their values at the end of the previous one. Maps and objects are iterated in insertion order; if the loop body modifies them, the entries it removes are not visited, and those it adds are. Each array element is read when its iteration begins, so changes made by the loop body are seen by later iterations.

```
for i in 1..10 { print(i, " ") }
for i, name in ["ada", "alan"] { println(i, name) }
for key, value in ({a: 1, b: 2}) { println(key, value) }
```

## Break and continue

`break` ends the innermost `for`, `switch` or `select` statement; `continue` starts the next iteration of the innermost `for` loop. A label can be used to refer to an outer statement.

```
BreakStmt    = "break" [ identifier ] .
ContinueStmt = "continue" [ identifier ] .
LabeledStmt  = identifier ":" Statement .
```

```
outer:
for row in grid {
  for cell in row {
    if cell == 0 { continue outer }
  }
}
```

## Return statements

`return` ends the execution of the current function, optionally giving its results. Deferred calls of the blocks being exited are executed first.

```
ReturnStmt = "return" [ ExpressionList ] .
```

## Yield statements

`yield` produces the next value (or pair of values) of an [iterator function](#iterator-functions) and suspends it until the iterator is advanced again. It makes the function that directly contains it an iterator function, so it may not appear at the top level of a module. Each value must be assignable to the corresponding type of the iterator, and all the `yield` statements of a function have the same number of values.

```
YieldStmt = "yield" ExpressionList .
```

## Throw statements

`throw` throws an exception. The value thrown must implement the [`error`](#interface-types) interface.

```
ThrowStmt = "throw" Expression .
```

When an exception is thrown, the execution of the current block is abandoned, its deferred calls are executed, and the exception propagates to the enclosing blocks and to the calling functions, until it reaches a `try` statement with a matching `catch` clause. If no `catch` clause matches in the main program, the program terminates with an error message and a stack trace; in a [task](#errors-in-tasks), the task ends, and the exception is thrown again where its result is awaited.

```
fn withdraw(account Account, amount int) {
  if amount > account.balance {
    throw errors.new("insufficient funds")
  }
  account.balance -= amount
}
```

## Try statements

A `try` statement executes a block and handles the exceptions thrown in it.

```
TryStmt     = "try" Block CatchClause { CatchClause } .
CatchClause = "catch" [ identifier [ Type ] ] Block .
```

If an exception is thrown in the `try` block, or in a function called from it, the `catch` clauses are examined in order, and the first matching one is executed:

- `catch e T { … }` matches exceptions whose type is `T` or, if `T` is an interface, implements it; in the block, `e` has type `T`. With a [union](#union-types), as in `catch e errors.NotFoundError | errors.TimeoutError { … }`, it matches the exceptions of all its members;
- `catch e { … }` matches any exception; in the block, `e` has type `error`;
- `catch { … }` matches any exception, without naming it.

If no clause matches, the exception continues to propagate. An exception thrown inside a `catch` block propagates normally; to rethrow the exception being handled, use `throw e`.

```
try {
  var config = load_config("app.json")
  start(config)
} catch e errors.NotFoundError {
  println("missing configuration file, using defaults")
  start(default_config)
} catch e {
  println("cannot start:", e.message())
  os.exit(1)
}
```

## Defer statements

`defer` schedules a function call to be executed when the enclosing *block* is exited, however it is exited: by reaching its end, with `return`, `break` or `continue`, or because an exception is propagating. Deferred calls are executed in the reverse order in which they were scheduled. This replaces the `finally` clause of other languages.

```
DeferStmt = "defer" Expression .
```

The expression must be a function or method call, not a conversion. The function and its arguments are evaluated when the `defer` statement is executed; the call itself happens when the block exits. If a deferred call throws an exception while another exception is propagating, the new exception replaces the old one.

```
fn copy_file(src string, dst string) {
  var input = os.open(src)
  defer input.close()

  var output = os.create(dst)
  defer output.close()

  io.copy(output, input)
} // output is closed first, then input, even if io.copy throws
```

Because `defer` is bound to the block, a `defer` inside a loop body is executed at the end of each iteration. A `defer` at the top level of a module is executed when all the statements of the module have been executed.

In a `return` statement, the results are evaluated before the deferred calls are executed.

## Select statements

The `select` statement waits on several channel operations at once. It is described in [Concurrency](#waiting-on-several-channels).

```
SelectStmt = "select" "{" { CommClause } "}" .
CommClause = ( "case" [ identifier ":=" ] Expression | "default" ) ":" { Statement ";" } .
```

# Errors and exceptions

Errors are values that implement the predeclared interface `error`, which has a single method `message() string`. They are thrown with `throw` and caught with `try`/`catch`. When an error is thrown for the first time, the runtime records its position and the stack trace, that is, the calls being executed at that point. If the same error is thrown again, as in `catch e { throw e }`, the original position and stack trace are kept. This requires an error that has an identity, such as a struct: if an error is a simple value, such as an enumerator, each `throw` records them again.

The standard module `std/errors` provides:

- `errors.new(message string) error`, which creates a generic error, of type `errors.Error`;
- `errors.wrap(cause error, message string) error`, which creates a generic error that adds context to another one: its message is `message`, followed by a colon and the message of the original error;
- `errors.cause(e error) ?error`, which returns the original error of an error created by `errors.wrap`, or `nil` for the other errors;
- `errors.stack(e error) string`, which returns the stack trace of an error, with one line for each call. It is empty if the error has not been thrown, or if it was thrown at the top level of a module;
- the error types thrown by the runtime and by the standard library, listed below;
- `errors.Failure`, which stands for the types of the errors that do not depend on a mistake in the program: see [Failures](#failures).

Programs can define their own error types, as structs with a `message` method:

```
type ValidationError struct {
  field string
  reason string
}

fn (e ValidationError) message() string {
  return e.field + ": " + e.reason
}

throw ValidationError{field: "email", reason: "missing @"}
```

## Run-time errors

The runtime throws the following errors, defined in `std/errors`:

Error | Thrown when
--- | ---
`TypeError` | An operation on a value of static type `any` is not valid for the actual value; a value of type `any` does not conform to the type it is assigned to; a type assertion fails; a condition is not a `bool`.
`NilError` | A field, method, index, call or arithmetic operation is applied to `nil`.
`IndexError` | An index or slice bound is out of range; `pop` or `remove` is called on an empty array.
`DivisionError` | An integer is divided by zero.
`ConversionError` | A [conversion](#conversions) fails, also because the value is `nil` or of an unsuitable type; a NaN is used as a map key.
`ChannelError` | A value is sent on a closed channel, a closed channel is closed again, or a channel is created with a negative capacity.
`IteratorError` | An iterator is advanced or closed while its body is being executed.
`StackOverflowError` | Function calls are nested too deeply, usually because a function calls itself forever.
`TimeoutError` | The time limit given to the `wait` method of a task expires.
`AssertionError` | A call to `assert` fails.
`ArgumentError` | A function of the [standard library](#standard-library) receives a value that it cannot accept, although its type is right.

The standard library throws further error types, such as `errors.NotFoundError` when a file does not exist, documented with each module.

## Failures

Some errors can also happen in a correct program, because they depend on something outside it: a file that does not exist, a text that is not valid, a time limit that expires. The others, such as `IndexError`, usually reveal a mistake in the program. `std/errors` gives a name to the [union](#union-types) of the first ones:

```
alias Failure = Error | NotFoundError | IOError | ParseError | ConversionError | TimeoutError
```

A program can catch them to show only their message, and let the others end it with a stack trace, which tells where the mistake is:

```
try {
  run(os.args())
} catch e errors.Failure {
  io.print_error(e.message())
  os.exit(1)
}
```

`Error`, the type of the errors created with `errors.new` and `errors.wrap`, is included, while the types declared by the program are not: they can be added, as in `catch e UsageError | errors.Failure { … }`. To catch every error, omit the type.

# Concurrency

## Tasks

A [`spawn` expression](#spawn-expressions) starts a function call in a new *task*, a lightweight thread of execution managed by the runtime, and yields a value that represents the task. The caller does not wait for the call to complete. The method `wait` waits for the task to end and returns the result of the function:

```
var user = spawn fetch_user(id)   // task[User]
var posts = spawn fetch_posts(id) // task[[]Post]
show(user.wait(), posts.wait())   // the two requests run concurrently
```

Method | Description
--- | ---
`t.wait()` | Waits until the task ends, and returns the results of its function, if any.
`t.wait(timeout float)` | Like `wait()`, but throws a `TimeoutError` if the task has not ended within the given [duration](#durations), in seconds. The task is not interrupted, and can be waited for again. If the duration is zero or negative, the other tasks can still run once before the time expires.

`wait` can be called several times, also by different tasks: if the task has already ended, it returns the same results immediately. Any function can be started with `spawn`, and any function can call `wait`.

When the result is not needed, `spawn` can be used as a statement:

```
spawn fn () {
  println("running in a task")
}()
```

Tasks are cheap: a program can run thousands of them.

### Errors in tasks

If the function executed by a task throws an exception and does not catch it, the task ends. What happens next depends on how the task was started:

- if `spawn` was used as a statement, nobody can wait for the task: the program terminates with an error message and a stack trace. Not even the main program can catch the exception, and its deferred calls are not executed;
- otherwise, the exception is kept in the task, and every call to `wait` throws it again, with its original stack trace. If `wait` has never thrown it when the program ends, it is reported on standard error, and the exit status is `1`.

```
var download = spawn fetch(url)
try {
  save(download.wait())
} catch e {
  println("download failed:", e.message())
}
```

## Cooperative scheduling

Only one task executes Loch code at any given time. A task runs without interruption until it reaches a *scheduling point*, where it waits and another task may run. The scheduling points are:

- waiting for a task with `wait`, if it has not ended yet;
- sending to or receiving from a channel, and `select`, if the operation cannot be performed immediately;
- blocking operations of the standard library, such as `time.sleep`, the functions of [`std/os`](#stdos) that access files, and those of [`std/io`](#stdio) that read the input;
- the end of the task.

The tasks that can proceed take turns, in the order in which they became able to do so: a new task when it was created, a task that was waiting when its wait ended. The order of execution is therefore predictable, except for what depends on time, on I/O and on the random choices of `select`.

As a consequence, the code between two scheduling points is executed atomically, and tasks cannot interfere with each other in the middle of it: there are no data races. A task that computes for a long time without reaching a scheduling point delays all the others; it can let them run by calling `time.sleep(0)`. The same applies to a loop that keeps trying a `select` with a `default` case, which never waits.

While a task waits for I/O, the others keep running, so programs that perform many I/O operations, such as servers and downloaders, benefit fully from tasks.

## Durations

Durations are numbers of seconds, of type `float`. This applies to `t.wait(timeout)` and to the whole standard library. The module `std/time` provides:

- `time.sleep(duration float)`, which suspends the current task for the given duration. If the duration is zero or negative, it only lets the other tasks run;
- the units `time.millisecond` (`0.001`), `time.second` (`1.0`), `time.minute` (`60.0`) and `time.hour` (`3600.0`), variables of type `float` that make durations more readable.

The rest of the module, which is about moments and dates, is described in [std/time](#stdtime).

```
import "std/time"

time.sleep(2)                      // 2 seconds: the int is converted to float
time.sleep(200 * time.millisecond) // 0.2 seconds
report.wait(5 * time.minute)       // report is a task; waits at most 300 seconds
```

## Channels

A task returns its results once, when it ends. To exchange a sequence of values while tasks are running, as between a producer and a consumer, use a channel. A [channel](#channel-types) is a queue through which tasks exchange values of type `T`.

Method | Description
--- | ---
`ch.send(v T)` | Sends `v`. On an unbuffered channel, the sender waits until a receiver takes the value; on a buffered channel, it waits only if the buffer is full. Sending on a closed channel throws a `ChannelError`.
`ch.receive() ?T` | Receives a value, waiting until one is available. After the channel has been closed and all its values have been received, it returns `nil`.
`ch.close()` | Closes the channel, signaling that no more values will be sent. The tasks waiting to receive get `nil`; for those waiting to send, `send` throws a `ChannelError`. Closing a closed channel throws a `ChannelError`.

`for v in ch` receives values until the channel is closed. Unlike `receive`, it distinguishes the end of the channel from a `nil` sent as a value, which is possible if `T` is `any` or an optional type.

```
fn produce(numbers channel[int]) {
  for i in 1..3 { numbers.send(i) }
  numbers.close()
}

var numbers = channel[int]()
spawn produce(numbers)
for n in numbers { println(n) } // 1, 2, 3
```

## Waiting on several channels

A `select` statement waits until one of several channel operations can proceed, and executes the corresponding case. If several can proceed, one is chosen at random. If none can proceed and there is a `default` case, it is executed immediately.

```
select {
  case msg := messages.receive():
    println("received", msg)
  case results.send(value):
    println("sent")
  case stop.receive():
    println("stopped")
  default:
    println("nothing ready")
}
```

The expression of each case must be a call to the method `send` or `receive` of a channel; only `receive` can be preceded by a variable, which has type `?T`. The channels and the values to send are evaluated once, in order, when the `select` statement begins; only the chosen operation is performed. A `select` without cases waits forever.

To limit the time spent waiting for a task, `select` is not needed: use `t.wait(timeout)`.

## Deadlock

A *deadlock* occurs when the main program and all the tasks that have not ended are waiting for each other: each of them is blocked in `wait`, in a channel operation, in a `select` statement or in an operation of `std/sync`, and none is waiting for something external, such as I/O or the passing of time. Since none of them can ever proceed, the runtime terminates the program with an error message that shows where the main program and each task are blocked. A deadlock is not an exception: it cannot be caught, and deferred calls are not executed.

```
var ch = channel[int]()
ch.send(1) // deadlock: no other task can receive the value
```

A call to `t.wait(timeout)` ends when the time expires, so it never causes a deadlock. If only some tasks are blocked forever while others can proceed, the program continues, and no error is reported.

## Synchronization

Since tasks only switch at [scheduling points](#cooperative-scheduling), most programs need no locks. When an operation on shared data contains a scheduling point, though, other tasks could see or modify the data in the middle of it. The type `Mutex` of the module `std/sync` prevents it: only one task at a time can hold a mutex.

A mutex is created by calling its type like a function: `sync.Mutex()`.

Method | Description
--- | ---
`m.lock()` | Locks the mutex. If another task holds it, waits until it is released; the tasks that are waiting obtain it in order of arrival. Waiting is a scheduling point.
`m.unlock()` | Releases the mutex, which must be held by the current task.

Locking a mutex that the current task already holds, or releasing one that it does not hold, throws a `sync.LockError`. With `defer`, the mutex is released however the block is exited:

```
import "std/sync"

var mutex = sync.Mutex()

fn increment() {
  mutex.lock()
  defer mutex.unlock()
  var value = load() // other tasks may run here...
  save(value + 1)    // ...but none can call load before this ends
}
```

A mutex is not released automatically when the task that holds it ends. To wait for a group of tasks, no special tool is needed: put them in an array, and call `wait` on each of them.

# Built-in functions

The following functions are predeclared.

Function | Description
--- | ---
`print(values ...any)` | Writes the values to standard output, separated by spaces.
`println(values ...any)` | Like `print`, followed by a newline.
`tostring(x any) string` | Returns a readable representation of `x`: numbers in decimal, `nil` as `"nil"`, enum values by name, arrays, maps, objects and structs in literal syntax, with the strings they contain in quotes. A `float` is written with the fewest digits that identify it: `4.0` as `4`, `0.1` as `0.1`. It has an exponent, as in `1e+16` and `1e-07`, only if its absolute value is at least `1e16`, because the last digits would no longer be exact, or if it is less than `0.000001` and not zero. Errors defined in `std/errors` are written as their type and message, as in `DivisionError: division by zero`. An object that contains itself is written as `...` when it is found again. Types with a `__tostring` metamethod use it.
`typeof(x any) string` | Returns the name of the actual type of `x`, such as `"int"`, `"[]string"`, `"object"`, `"User"` or `"nil"`.
`assert(cond bool, values ...any)` | Throws an `AssertionError` if `cond` is false, with a message made of the values.
`clone(x T) T` | Returns a shallow copy of an array, map, object or struct: a new object containing the same elements, entries or fields. Other values are returned unchanged.
`next(it iter[T]) (?T, bool)` | Advances an iterator; returns the next value and `true`, or `nil` and `false` when the iteration is over. For `iter[K, V]`, it returns `(?K, ?V, bool)`. Since its results depend on the iterator, `next` can only be called, and not used as a value.
`min(a T, b ...T) T`, `max(a T, b ...T) T` | Return the smallest or largest of their arguments, which must be ordered. If the arguments have different types, `T` is the one in which they are [compared](#comparison): for numbers, the widest.

# Standard library

The standard library is a set of modules, whose paths begin with `std/`. In this document, `std/errors` is described in [Errors and exceptions](#errors-and-exceptions), `std/sync` in [Synchronization](#synchronization) and the durations of `std/time` in [Durations](#durations).

Two modules never export the same name, and none exports a predeclared one: any number of them can be imported with `import .`, which is required to call their functions with [uniform function call syntax](#uniform-function-call-syntax). Functions that search for something return `nil` if there is nothing to return. Those that receive a value they cannot accept throw an `errors.ArgumentError`.

## std/math

Name | Description
--- | ---
`pi`, `e` | The mathematical constants π and e, of type `float`, like the next ones.
`inf` | The positive infinity.
`nan` | A value that is not a number, such as the result of `0.0 / 0.0`. It is different from every number, including itself: see `is_nan`.
`floor(x float) int` | The largest integer that is not greater than `x`.
`ceil(x float) int` | The smallest integer that is not less than `x`.
`round(x float) int` | The integer nearest to `x`. Halfway cases are rounded away from zero: `round(-2.5)` is `-3`.
`abs[T number](x T) T` | The absolute value of `x`.
`sign[T number](x T) int` | `1` if `x` is positive, `-1` if it is negative, `0` if it is zero or NaN.
`clamp[T ordered](x T, low T, high T) T` | `x` if it is between `low` and `high`, otherwise the nearest of the two. Throws an `ArgumentError` if `low` is greater than `high`.
`sqrt(x float) float`, `cbrt(x float) float` | The square and the cube root.
`pow(x float, y float) float` | `x` raised to the power of `y`.
`exp(x float) float` | `e` raised to the power of `x`.
`log(x float) float`, `log2(x float) float`, `log10(x float) float` | The natural logarithm, and those in base 2 and 10.
`hypot(x float, y float) float` | The square root of `x * x + y * y`, computed so that the squares cannot be too large.
`sin(x float) float`, `cos(x float) float`, `tan(x float) float` | The trigonometric functions of an angle in radians.
`asin(x float) float`, `acos(x float) float`, `atan(x float) float` | Their inverse functions.
`atan2(y float, x float) float` | The angle, between `-pi` and `pi`, of the point `(x, y)` with respect to the positive x axis. Note the order of the parameters.
`is_nan(x float) bool` | Reports whether `x` is NaN.
`is_inf(x float) bool` | Reports whether `x` is positive or negative infinity.

The functions `floor`, `ceil` and `round` throw a `ConversionError` if the result is out of the range of `int`, like the [conversion](#conversions) `int(x)`, which truncates towards zero. The others follow the rules of floating-point arithmetic: where a function is not defined, as in `sqrt(-1)`, the result is NaN.

```
import "std/math"

math.sqrt(2)                     // 1.4142135623730951
math.abs(-3)                     // 3, an int
["a", "b", "c"][math.floor(1.9)] // "b"
```

## std/random

Name | Description
--- | ---
`between(low int, high int) int` | An integer from `low` to `high`, both included. Throws an `ArgumentError` if `low` is greater than `high`.
`fraction() float` | A number from 0, included, to 1, excluded.
`seed(value int)` | Determines all the numbers that follow: after calls with the same value, they are the same.

The program has only one generator of random numbers, also used by the functions `shuffle`, `shuffled` and `random_item` of [`std/arrays`](#stdarrays). At each execution it gives different numbers, unless the program calls `seed`. The numbers that follow a call to `seed` may change with the version of Loch. The choices of [`select`](#select-statements) do not depend on it.

The numbers are suitable for games, simulations and tests, but not for passwords and other secrets, because they can be predicted.

```
import . "std/arrays"
import "std/random"

random.between(1, 6)          // a roll of a die
random.fraction() < 0.1       // true once in ten
["Ada", "Alan"].random_item() // one of the names
```

## std/strings

As in the rest of the language, indexes count bytes, while a character is a Unicode code point. The width of a string, in `pad_start` and `pad_end`, is its number of characters.

Name | Description
--- | ---
`contains(s string, part string) bool` | Reports whether `part` is in `s`.
`starts_with(s string, prefix string) bool`, `ends_with(s string, suffix string) bool` | Report whether `s` begins with `prefix`, or ends with `suffix`.
`index_of(s string, part string) ?int`, `last_index_of(s string, part string) ?int` | The index of the first or last occurrence of `part` in `s`, or `nil` if there is none.
`upper(s string) string`, `lower(s string) string` | `s` in upper or lower case.
`trim(s string) string`, `trim_start(s string) string`, `trim_end(s string) string` | `s` without the white space at both ends, at the beginning or at the end.
`remove_prefix(s string, prefix string) string`, `remove_suffix(s string, suffix string) string` | `s` without the given prefix or suffix, or `s` itself if it does not have it.
`replace(s string, old string, new string) string` | `s` with all the occurrences of `old`, which cannot be empty, replaced by `new`.
`repeat(s string, times int) string` | `s` repeated the given number of times, which cannot be negative.
`pad_start(s string, width int, fill string) string`, `pad_end(s string, width int, fill string) string` | `s` with `fill` added at the beginning, or at the end, as many times as necessary to reach the given width. The last repetition may be incomplete. If `s` is already long enough, the result is `s`. `fill` cannot be empty.
`split(s string, separator string) []string` | The parts of `s` between the occurrences of `separator`, which cannot be empty. They are always one more than the occurrences: `split("", ",")` is `[""]`.
`cut(s string, separator string) (string, ?string)` | The parts of `s` before and after the first occurrence of `separator`, which cannot be empty. If there is none, they are `s` and `nil`.
`lines(s string) []string` | The lines of `s`, without the characters that end them: `"\n"` or `"\r\n"`. If the last line ends with them, no empty line follows it.
`words(s string) []string` | The parts of `s` separated by white space, none of which is empty.
`chars(s string) []string` | The characters of `s`.
`join[T any](items []T, separator string) string` | The text of all the items, converted as by `tostring`, with `separator` between each one and the next.
`is_letter(s string) bool`, `is_digit(s string) bool`, `is_space(s string) bool` | Report whether `s` is not empty and contains only letters of any alphabet, only digits from `0` to `9`, or only white space.
`code_of(char string) int` | The Unicode code point of a string that contains exactly one character.
`from_code(code int) string` | The character with the given Unicode code point.

These functions throw an `ArgumentError` if an argument does not respect the conditions above, or if the result would be longer than 2^30 bytes.

```
import . "std/strings"

"  Ada Lovelace ".trim().lower().words()  // ["ada", "lovelace"]
"7".pad_start(3, "0")                     // "007"
"a,b,c".split(",").join(" - ")            // "a - b - c"
var name, value = "title: Home".cut(": ") // "title" and "Home"

var line = "name=ada"
var i = line.index_of("=")
if i != nil { println(line[i + 1:]) } // ada
```

A string built by adding many parts with `+` is copied each time. It is faster to put the parts in an array and use `join`.

## std/arrays

Name | Description
--- | ---
`sort[T ordered](items []T)` | Sorts the array.
`sort_by[T any, K ordered](items []T, key fn(T) K)` | Sorts the array by the key of each element. `key` is called once for each one.
`sort_with[T any](items []T, compare fn(T, T) int)` | Sorts the array with a function that compares two elements. Its result is negative if the first one comes before the second, positive if it comes after, and zero if their order is not important.
`sorted[T ordered](items []T) []T`, `sorted_by[T any, K ordered](items []T, key fn(T) K) []T`, `sorted_with[T any](items []T, compare fn(T, T) int) []T` | Like `sort`, `sort_by` and `sort_with`, but return a sorted copy.
`reverse[T any](items []T)` | Reverses the order of the elements.
`reversed[T any](items []T) []T` | Like `reverse`, but returns a reversed copy.
`shuffle[T any](items []T)` | Puts the elements in a random order.
`shuffled[T any](items []T) []T` | Like `shuffle`, but returns a shuffled copy.
`random_item[T any](items []T) T` | An element chosen at random. Throws an `ArgumentError` if there are none.
`has[T comparable](items []T, item T) bool` | Reports whether `item` is in the array.
`position[T comparable](items []T, item T) ?int` | The index of the first element equal to `item`, or `nil` if there is none.
`find[T any](items []T, test fn(T) bool) ?T` | The first element for which `test` returns `true`, or `nil` if there is none.
`count[T any](items []T, test fn(T) bool) int` | The number of elements for which `test` returns `true`.
`some[T any](items []T, test fn(T) bool) bool`, `every[T any](items []T, test fn(T) bool) bool` | Report whether `test` returns `true` for at least one element, or for all of them. If the array is empty, `some` returns `false` and `every` returns `true`.
`filter[T any](items []T, test fn(T) bool) []T` | The elements for which `test` returns `true`.
`without_nil[T any](items []?T) []T` | The elements that are not `nil`. Unlike the result of `filter`, the new array has a type that excludes `nil`.
`map_all[T, U any](items []T, change fn(T) U) []U` | The results of `change` for each element.
`reduce[T, U any](items []T, start U, combine fn(U, T) U) U` | The elements combined in one value: `combine` is called with `start` and the first element, then with its result and the second element, and so on. The result is the last one, or `start` if the array is empty.
`unique[T hashable](items []T) []T` | The elements without repetitions, in the order in which they first appear.
`group_by[T any, K hashable](items []T, key fn(T) K) map[K][]T` | The elements divided by key. The keys are in the order in which they first appear.
`concat[T any](items []T, others ...[]T) []T` | The elements of the first array followed by those of the others.
`flatten[T any](arrays [][]T) []T` | The elements of all the given arrays, one array after the other.
`filled[T any](length int, value T) []T` | An array whose elements are all `value`. If it is a reference, they all refer to the same object. Throws an `ArgumentError` if `length` is negative or greater than 2^26.

The functions that modify an array return nothing. The others return new arrays, which contain the same elements: the objects that they refer to are not copied.

Sorting is stable: elements that are equal, or have equal keys, keep their order. Elements and keys are compared as by the operator `<`, except that NaN comes before all the other numbers. The functions `unique` and `group_by` compare values as the keys of a [map](#map-types-and-objects) do, and throw the same exceptions for those that cannot be keys.

If a function given as an argument modifies the array, the effect is the same as in the body of a `for` statement on it. The functions that sort an array are an exception: they replace its elements only at the end, so the changes made in the meantime are lost. If the function throws an exception, the array being sorted does not change.

```
import . "std/arrays"

var words = ["pear", "fig", "apple", "kiwi"]
words.sorted()                                     // ["apple", "fig", "kiwi", "pear"]
words.sorted_by(fn (w) int { return w.length })    // ["fig", "pear", "kiwi", "apple"]
words.filter(fn (w) bool { return w.length == 4 }) // ["pear", "kiwi"]
words.map_all(fn (w) int { return w.length })      // [4, 3, 5, 4]
words.group_by(fn (w) int { return w.length })     // {4: ["pear", "kiwi"], 3: ["fig"], 5: ["apple"]}

var i = words.position("fig")
if i != nil { words.remove(i) }
```

The random choices of `shuffle`, `shuffled` and `random_item` can be repeated with the function `seed` of [`std/random`](#stdrandom).

There are no functions for the sum, the smallest and the largest element, because the language already offers what is needed. The last two calls throw an `IndexError` if the array is empty:

```
var xs = [3, 1, 2]
xs.reduce(0, fn (a, b) int { return a + b }) // 6
min(xs[0], xs...)                            // 1
max(xs[0], xs...)                            // 3
```

If an array has static type `any`, the other arguments determine the type that its elements must have, as for every [generic function](#type-arguments). If `data` holds a `[]any`, `data.has("a")` requires a `[]string` and throws a `TypeError`: write `[]any(data).has("a")`.

## std/io

Standard input and standard error. To write to standard output, use the [predeclared functions](#built-in-functions) `print` and `println`.

Name | Description
--- | ---
`read_line() ?string` | The next line of the input, or `nil` at its end.
`input_lines() iter[string]` | An iterator on the remaining lines of the input. They are read one at a time: those that follow the end of the iterator can still be read.
`read_all() string` | The rest of the input, up to its end.
`print_error(values ...any)` | Like `println`, but writes to standard error, which is meant for messages that are not part of the result of the program.

Lines are returned without the characters that end them, like those of the function `lines` of [`std/strings`](#stdstrings). If the input cannot be read, the functions throw an `errors.IOError`.

Waiting for the input is a [scheduling point](#cooperative-scheduling): the other tasks run in the meantime. If several tasks read the input, each line goes to only one of them. In the [interactive session](#interactive-session), the functions read the lines that follow the entry that calls them.

```
import "std/io"

print("What is your name? ")
var name = io.read_line()
if name == nil {
  io.print_error("no name")
} else {
  println("hello, ${name}")
}

var total = 0.0
for line in io.input_lines() { total += float(line) }
println(total)
```

## std/os

The program and its environment, files and directories.

Name | Description
--- | ---
`args() []string` | The arguments of the program: those that follow its file in the [command line](#the-loch-command).
`exit(status int)` | [Ends the program](#program-execution) immediately, with the given exit status. Throws an `ArgumentError` if it is not from 0 to 255.
`env(name string) ?string` | The value of an environment variable, or `nil` if it is not set.
`read_file(path string) string` | The content of a file.
`read_resource(path string) string` | The content of a [resource](#resources), a file that is part of the program.
`write_file(path string, content string)` | Writes a file, replacing its content if it exists.
`append_file(path string, content string)` | Adds the content at the end of a file, creating it if it does not exist.
`file_lines(path string) iter[string]` | An iterator on the lines of a file, without the characters that end them, like the function `lines` of [`std/strings`](#stdstrings).
`remove_file(path string)` | Deletes a file.
`exists(path string) bool` | Reports whether there is a file or a directory that the program can access.
`is_dir(path string) bool` | Reports whether there is a directory that the program can access.
`rename(from string, to string)` | Renames or moves a file or a directory. If there is already a file with the new path, it is replaced.
`list_dir(path string) []string` | The names of the files and directories in a directory, sorted.
`make_dir(path string)` | Creates a directory, and those that should contain it if they do not exist. If the directory already exists, it does nothing.
`remove_dir(path string)` | Deletes an empty directory.
`join_path(parts ...string) string` | The parts of a path joined with the separator of the operating system. The result is simplified: `join_path("a", "..", "b", "c.txt")` is `"b/c.txt"`.
`parent_dir(path string) string` | The path without its last part, or `"."` if there is only one.
`file_name(path string) string` | The last part of a path.
`extension(path string) string` | The extension of a path, including the dot, such as `".txt"`, or an empty string if there is none. The dot at the beginning of the name of a hidden file does not count.

If a file or directory does not exist, the functions that access it throw an `errors.NotFoundError`. If there is any other problem, such as a missing permission, they throw an `errors.IOError`. Relative paths start from the current directory of the program, not from that of the module, except for `read_resource`.

Strings are sequences of bytes, so these functions are not only for text: `[]byte(read_file("image.png"))` contains the bytes of a file.

All the functions that access files and directories are [scheduling points](#cooperative-scheduling): the other tasks run while one waits, so several files can be read at the same time.

```
import "std/os"

var tasks = [spawn os.read_file("a.txt"), spawn os.read_file("b.txt")]
for t in tasks { println(t.wait().length) }
```

There are no files to open and close. To process a large file, `file_lines` reads it a little at a time, and lets the other tasks run while it does. The file is open from the first step of the iterator, which is also when an exception is thrown if it does not exist, to its end. A `for` statement [always closes its iterator](#iterator-functions), and therefore the file.

```
import "std/os"
import . "std/strings"

for line in os.file_lines("server.log") {
  if line.contains("ERROR") {
    println(line)
    break // the file is closed
  }
}
```

### Resources

Resources are the files that are part of a program, but are not modules, such as a template or the default settings. `read_resource` finds them wherever the program is executed from, because their paths are relative to the directory of the main module: the one given to `loch run`, whichever module calls the function. In the interactive session, they are relative to the current directory. An [executable](#executables) created from a directory contains its resources.

```
import "std/os"

var template = os.read_resource("templates/page.html")
```

The parts of the path are separated by `/` on every operating system, and the case of the letters must be that of the files, even where the operating system ignores it. An `ArgumentError` is thrown if the path is absolute, leaves the directory of the main module, or contains a hidden name, which begins with a period. Resources cannot be modified.

## std/cli

Programs with commands, arguments and options. A program is described by a struct of type `Command`, from which the module also obtains the instructions.

```
import "std/cli"
import "std/os"

var add = cli.Command{
  name: "add",
  aliases: ["new"],
  summary: "add an item",
  arguments: [cli.Argument{name: "title", repeated: true}],
  options: [
    cli.Option{long: "due", short: "d", type: cli.Type.date, summary: "the last day to do it"},
    cli.Option{long: "copies", type: cli.Type.int, default: 1, summary: "how many items to add"},
  ],
  run: fn (args) {
    var title []string = args.title
    println(title, args.due, args.copies)
  },
}
var program = cli.Command{name: "todo", summary: "A list of things to do.", commands: [add]}
cli.run(program, os.args())
```

With the arguments `add buy milk -d 2027-01-31`, it prints `["buy", "milk"] 2027-01-31 1`. With `add --help`, it prints:

```
add an item

Usage: todo add TITLE... [OPTIONS]
Aliases: new

Options:
  -d, --due YYYY-MM-DD   the last day to do it
      --copies NUMBER    how many items to add (default: 1)
  -h, --help             show these instructions
```

`run(program Command, args []string)` executes the command that the arguments ask for. The types of the module are:

```
type Command struct {
  name string
  aliases ?[]string   // other names
  summary string      // a line, for the list of the commands
  description ?string // a longer text for its own instructions, instead of summary
  arguments ?[]Argument
  options ?[]Option
  commands ?[]Command
  run ?fn(object)
}

type Argument struct {
  name string
  type ?Type // Type.string if omitted
  optional ?bool
  repeated ?bool
  default any // the value if it is not given, which makes it optional
  summary ?string
}

type Option struct {
  long string   // the name after --, as in --due
  short ?string // a letter after -, as in -d
  type ?Type    // if omitted, the option is a flag
  required ?bool
  default any // the value if it is not given, otherwise nil
  summary string
}

type Type enum { string, int, float, date }

type UsageError struct { reason string } // an error
```

- **Commands.** A command contains either arguments or other commands, such as `add` in `tool remote add`. In the second case it can also have a function `run`, for when none of the commands is given. A program without commands is a single `Command` with its function.
- **Arguments** are recognized by their position. Only the last ones can be optional, and only the last one can be repeated: its value is an array, which is empty only if it is also optional.
- **Options** can be written in any order, also among the arguments. The value follows a space or `=`: `--due 2027-01-31`, `--due=2027-01-31`, `-d 2027-01-31`. If it begins with `-` and is not a number, it needs `=`. A flag has no value: it is `true` if it is given, and `false` otherwise. Several short names can be joined, as in `-nv`, and only the last one can have a value. All the words after `--` are arguments.
- **Common options.** The options of a command are also accepted by the commands that it contains, before and after their names.
- `--help` and `-h` are always available, and show the instructions of the command that precedes them.

The function of a command receives an [object](#objects) with an entry for each of its arguments and options, including those that were not given. The hyphens of the names become underscores: the value of `--dry-run` is `args.dry_run`. The values already have the required type; that of a date is a `Date` of [`std/time`](#stdtime). As in every object, a wrong name gives `nil`, and the names of its members, such as `length`, need the index: `args["length"]`. When there are many values, the object can be [converted](#conversions) to a struct, so that the checker knows their types.

If the arguments are wrong, `run` prints the reason and the instructions on the standard error, and [ends the program](#program-execution) with the exit status 2. It does the same if the command throws a `UsageError`, for the mistakes that only the command can find. If the command throws an [`errors.Failure`](#failures), `run` prints only its message, and the exit status is 1. The other errors are not caught.

The description of a program is verified entirely each time that it is executed, whatever its arguments are. If it is not valid, for example because two options have the same name, a required one has a default value or a default value has the wrong type, `run` throws an `errors.ArgumentError`.

## std/json

Texts in the format [JSON](https://www.rfc-editor.org/rfc/rfc8259).

Name | Description
--- | ---
`decode(text string) any` | The value described by a text.
`encode(value any) string` | The text that describes a value, on a single line and without spaces.
`encode_pretty(value any) string` | Like `encode`, but each element and each entry has its own line, indented with two spaces for each level.

`decode` returns dynamic values: a JSON object becomes an `object`, with the entries in the same order, an array becomes a `[]any`, and `null` becomes `nil`. A number becomes an `int` if it is written without a fraction and an exponent, as `3`, and is in the range of `int`; otherwise, as `3.0` and `3e2`, it becomes a `float`. If an object contains the same key several times, the last value counts. To obtain values of other types, and check at the same time that the data is what the program expects, use a [conversion](#conversions).

If the text is not valid, `decode` throws an `errors.ParseError`, whose message contains the line and the column of the mistake.

`encode` accepts what JSON can describe. Besides the values returned by `decode`:

- structs become objects, with one entry per field;
- enumerators become strings that contain their names;
- the keys of a map can be strings, integers or enumerators, and are written as strings;
- a `float` always has a fraction or an exponent, as in `2.0`, so that `decode` returns a `float` again.

[Metamethods](#metamethods) such as `__tostring` are ignored. Any other value throws an `errors.ArgumentError`: functions, tasks and the like, infinity and NaN, strings that are not valid UTF-8, and arrays, maps and structs that contain themselves.

```
import "std/json"

type Level enum { low, high }
type Task struct {
  title string
  level Level
  note ?string
}

var task = Task(json.decode(`{"title": "Study", "level": "high"}`))
task.level == Level.high // true
task.note                // nil: the entry is missing
json.encode(task)        // {"title":"Study","level":"high","note":null}
```

Both functions throw an exception if there are more than 10,000 arrays and objects inside each other.

## std/fmt

Numbers written in a given format.

Name | Description
--- | ---
`fixed(x float, decimals int) string` | `x` with the given number of decimal places.
`scientific(x float, decimals int) string` | Like `fixed`, but in scientific notation: `scientific(12345, 2)` is `"1.23e+04"`.
`grouped(n int, separator string) string` | `n` with a separator between the groups of three digits.
`to_base(n int, base int) string` | `n` in the given base. The digits after `9` are lowercase letters.
`from_base(text string, base int) int` | The number that a text represents in the given base. The letters can also be uppercase.

Like the function `round` of [`std/math`](#stdmath), `fixed` and `scientific` round halfway cases away from zero: `fixed(2.5, 0)` is `"3"`. What counts is the actual value of the `float`, so `fixed(2.675, 2)` is `"2.67"`, because the `float` nearest to 2.675 is a little smaller. A result made of zeros has no sign. Infinity and NaN are written as by `tostring`.

An `ArgumentError` is thrown if `decimals` is not from 0 to 1000, or `base` from 2 to 36. If the text given to `from_base` is not a number in that base, or is out of the range of `int`, a `ConversionError` is thrown, as by the [conversion](#conversions) `int(text)`.

There is no function that interprets a format, like `printf` in other languages: [string interpolation](#string-interpolation) combines the parts of a text, and `pad_start` and `pad_end` of [`std/strings`](#stdstrings) align them.

```
import . "std/fmt"
import . "std/strings"

var price = 1234.5
"total: ${price.fixed(2)}"               // "total: 1234.50"
(1234567).grouped(",")                   // "1,234,567"
"#" + (10).to_base(16).pad_start(2, "0") // "#0a"
from_base("ff", 16)                      // 255
```

## std/time

Durations, moments and dates. The function `sleep` and the units of time are described in [Durations](#durations).

A *moment* is the number of seconds since the beginning of 1970 in UTC, of type `float`, known as Unix time. It is negative before 1970. The difference between two moments is a duration, and a moment plus a duration is another moment.

Name | Description
--- | ---
`now() float` | The current moment.
`clock() float` | The time elapsed since a moment that never changes during the execution of the program. The difference between two results is an exact duration, even if the clock of the computer is adjusted in the meantime.
`date(year int, month int, day int) Date` | A date. It must exist.
`today() Date` | The current date.
`parse_date(text string) Date` | The date that a text such as `"2027-01-31"` represents.
`local(moment float) DateTime` | The date and time of a moment, in the time zone of the computer.
`utc(moment float) DateTime` | The date and time of a moment, in UTC.
`parse_date_time(text string) DateTime` | The date and time that a text such as `"2027-01-31T15:04:05+01:00"` represents.

`Date` is a struct that represents a day, with the fields `year`, `month` and `day`, of type `int`. Months and days begin from 1.

Method of `Date` | Description
--- | ---
`weekday() int` | The day of the week, from 1 (Monday) to 7 (Sunday).
`add_days(count int) Date` | The date `count` days later, or earlier if `count` is negative.
`add_months(count int) Date` | The same day of another month, or the last day of that month if it is shorter: one month after January 31 is February 28 or 29.
`days_until(other Date) int` | The number of days from this date to the other, negative if the other comes first.
`moment() float` | The moment when the day begins, in the time zone of the computer.
`utc_moment() float` | The moment when the day begins in UTC.

`DateTime` is a struct that represents a moment as it appears on the calendar and on the clock of a place. Its fields are `year`, `month`, `day`, `hour`, `minute`, `second` and `microsecond`, of type `int`, and `offset`, a duration of type `float`: how far that clock is ahead of UTC, or behind it if it is negative.

Method of `DateTime` | Description
--- | ---
`date() Date` | The day, without the time.
`moment() float` | The moment that it represents.

Both types define [`__compare`](#metamethods), so their values can be compared and sorted, but they cannot be the keys of a map: use the text of a date instead. Two values of type `DateTime` with different offsets are equal if they represent the same moment.

```
import "std/time"

var due = time.parse_date("2027-01-31")
due.add_months(1)            // 2027-02-28
due.weekday()                // 7
due < time.date(2027, 2, 1)  // true
time.today().days_until(due) // the days that remain

var departure = time.parse_date_time("2027-01-31T15:04:05+01:00")
time.utc(departure.moment())           // 2027-01-31T14:04:05Z
time.local(time.now() + 2 * time.hour) // two hours from now
```

Texts follow the standard [ISO 8601](https://www.iso.org/iso-8601-date-and-time-format.html), of which these forms are accepted:

- a date is `YYYY-MM-DD`;
- a date and time is a date, the letter `T`, the time and the offset, such as `2027-01-31T15:04:05.25+01:00`;
- the time is `HH:MM` or `HH:MM:SS`. The seconds can have a fraction, after a period or a comma, whose digits after the sixth are ignored;
- the offset is `Z` for UTC, or a sign followed by `HH:MM` or `HH`. It cannot be omitted, because without it the text does not represent a moment.

The other forms of the standard are not accepted: those without hyphens and colons, weeks, days of the year, incomplete dates, the hour `24` and the leap second `60`. The standard also excludes the offset `-00:00`, a space instead of the `T`, and lowercase letters, which other formats allow. If a text is not valid, a `ConversionError` is thrown.

[`tostring`](#built-in-functions) and `println` write values in the same format: always with the seconds, with the fraction only if it is not zero, and with `Z` if the offset is zero. The text can therefore be read again. To write a moment without the fraction, remove it first: `time.local(int(time.now()))`.

The years go from 0 to 9999. An `ArgumentError` is thrown if a date does not exist, or if the result of an operation would be outside these years. The fields can be modified, and a struct literal can contain any number: the operations that need a valid value, which are all except comparisons between dates, `date` and `tostring`, throw an `ArgumentError` if it is not.

Moments are rounded to microseconds. The only time zones are UTC and that of the computer, whose rules determine the offset of each moment, including daylight saving time. If the clocks change at midnight, the day begins at the first moment that belongs to it. Offsets are rounded to whole minutes, which only matters for the times before the introduction of time zones.

For [`std/json`](#stdjson), both types are structs like the others, and become objects. To write them as texts, use fields of type `string`, with `tostring` and `parse_date`.

# The loch command

Loch programs are run with the `loch` command.

Command | Description
--- | ---
`loch run [--no-jit] file.loch [args…]` | Checks and runs a program, starting from the given module. The arguments are available through `os.args()`.
`loch check file.loch` | Checks a program without running it.
`loch build [-o output] [--runtime loch] path` | Creates an [executable](#executables) that contains a program and the interpreter. The path is that of a file or a directory.
`loch fmt [--check] path…` | Rewrites source files in the [canonical format](#formatting). For a directory, it considers all the `.loch` files that it contains.
`loch version` | Prints the version of Loch, such as `loch v0.1.0`. With `--licenses`, it prints the licenses of Loch and of the software that it contains instead, which must accompany the executables that are distributed.
`loch` | Starts an interactive session (REPL).

`loch run`, `loch check` and `loch build` accept the option `--strict`, which enables [strict mode](#strict-mode).

On some computers, the interpreter translates the parts of a program that take the most time to machine code while it is running. This only affects the speed, and not the results. `loch run` accepts the option `--no-jit`, which prevents it.

## Program execution

Before executing a program, `loch run` reads and checks the given module and all the modules it imports. If the checker finds errors, they are all reported and nothing is executed. Then the given module is [executed](#module-execution), and the program ends when its top-level statements are complete. The program does not wait for other tasks; to wait for them, use their `wait` method. `os.exit(status)`, which can be called by any task, ends the program immediately: deferred calls are not executed, and the exceptions of tasks that were never waited for are not reported. In the [interactive session](#interactive-session), it ends the session.

The exit status of `loch run` is:

- `0` if the program completes normally (or the status given to `os.exit`);
- `1` if an exception is not caught, including those of [tasks](#errors-in-tasks) that were never waited for, or if a [deadlock](#deadlock) occurs; the error message and stack trace are written to standard error;
- `2` if the checker reports errors.

`loch check` ends with status `0` if the program is valid, `2` otherwise.

## Executables

`loch build` puts a program and the interpreter in a single executable file, which can be run on computers where Loch is not installed. The program is checked first, and nothing is created if there are errors. The option `-o`, which like the others precedes the path of the program, gives the path of the executable; by default it is created in the current directory, with the name of the file without `.loch`, or of the directory (if it is for Windows, with the extension `.exe`). If the file already exists, it is replaced only if it was created by `loch build` too.

```
loch build -o todo examples/todo/main.loch
./todo add "buy the milk"
```

The executable behaves like `loch run` with the same program, and ends with the same status. All its arguments are for the program, which receives them from `os.args()`: there are no commands or options of `loch`.

The path given to `loch build` determines what the executable contains:

- for a file, that module and all the modules it imports;
- for a directory, the main module is its file `main.loch`. Besides the modules it imports, even from other directories, the executable contains all the files in the directory and in its subdirectories, which are listed. Only hidden files and directories, whose names begin with a period, links to directories, and the executables created by `loch build` are excluded.

The program reads its modules and its [resources](#resources) from the executable, and not from the file system any more. The resources are only included when a directory is given: otherwise, `read_resource` throws a `NotFoundError`. The other functions of [`std/os`](#stdos) work as usual, on the files of the computer where the program is executed. In error messages, the paths of the modules are relative to a directory that contains all of them.

The program is not compiled, and its source code can be extracted from the executable. By default, the executable is for the same operating system and processor as the `loch` command that creates it. To create one for another system, give the `loch` executable of that system with the option `--runtime`. It is not executed, but only copied. Its version must be the same as that of the command, because the program has been checked by the latter.

```
loch build --runtime loch-linux -o todo-linux examples/todo/main.loch
loch build --runtime loch.exe examples/todo // creates todo.exe
```

`loch build` ends with status `0` if the executable has been created, `2` otherwise.

## Formatting

White space at the beginning of a line has no meaning in Loch, so programs may be indented in any way. The canonical format, produced by `loch fmt` and used in this document, is only a matter of white space. The author decides where lines end, and `loch fmt` never splits or joins them. For the rest, there is only one format, with no options to change it.

Indentation:

- each level of indentation is two spaces;
- the content of every pair of brackets is indented by one level, including the `case` and `default` clauses of `switch` and `select` statements; the statements of a clause, when they are on separate lines, are indented by one more level;
- several brackets opened on the same line indent their content only once;
- a line that continues the statement, or the element of a list, of the previous line is indented by one more level, but the block of a statement is always indented as if its header were on a single line.

```
switch status {
  case 200..299:
    println("success")
  default:
    println("error")
}
```

Spaces inside a line:

- there is one space on both sides of binary operators, `=` and `:=`, and one after commas, colons and semicolons, but none around the `:` of a slice or the operators `..` and `..<`;
- there is no space between a unary operator and its operand, around `.` and `?.`, or inside parentheses and square brackets;
- one-line blocks and type bodies have a space inside the braces, as in `{ return x }`, `struct { x int }` and `{ }`; map and struct literals do not, as in `{a: 1}`, `Point{x: 1}` and `{}`;
- the parameters of a function literal and the receiver of a method are separated from `fn`, as in `fn (x) { … }`, while those of a function type are not, as in `fn(int) string`;
- the names and types of fields, and the statements of one-line clauses, are not aligned in columns.

Lines:

- there is never more than one empty line in a row, and none at the beginning or at the end of the file, of the content of brackets, and of the statements of a clause;
- semicolons that have no effect, such as those at the end of a line, are removed.

Comments:

- the comments at the end of consecutive lines are aligned, one space after the longest of those lines;
- a comment on its own line is indented like the code that follows it, or like the content of the brackets if there is nothing else before the closing one. Before a `case` or `default` clause, it is aligned with the clause, unless it was indented more than the clause: then it belongs to the statements of the previous one;
- a comment on its own line that was aligned with the one at the end of the previous line continues it, and remains aligned with it.

```
fn area(w int, h int) int {
  var a = w * h // in square meters,
                // like the other areas
  // Nothing else to do.
  return a
}
```

`loch fmt` never changes the text of comments, except for the spaces at their end, and that of literals. In particular, the lines of a raw string literal are left as they are, because their white space is part of the value.

`loch fmt` rewrites the files that are not in the canonical format and prints their names. Its arguments are files or directories: for a directory, it considers all the files with extension `.loch` in it and in its subdirectories, except those whose name, or that of a subdirectory that contains them, begins with a period. With the option `--check` it only prints the names, without changing the files. It does not check types, but a file that contains a syntax error is reported and left as it is, while the others are formatted. The exit status is `2` if there were errors; otherwise it is `1` if `--check` found files to format, and `0` in all the other cases.

## Interactive session

Started without arguments, `loch` reads declarations and statements from the terminal, and checks and executes each of them as soon as it is complete, in a single module that persists for the whole session. When an entry is an expression, its value is printed, with strings in quotes. Uncaught exceptions are reported, and the session continues. If an entry is not complete, for instance because a brace has not been closed, it continues in the next line. An entry that is already complete is executed immediately, so the next line cannot continue it with a period, as it could [in a file](#semicolons). Unlike in a file, a name that has already been declared can be declared again: the new declaration replaces the previous one, also for the functions that already use the name. If its type has changed, they work with the new value where they can, and otherwise throw an exception, such as a `TypeError`, when they are executed. Their calls to a [generic function](#generics) that has been declared again keep their type arguments, if the number of type parameters has not changed; otherwise, inferred type arguments become `any`. Tasks that have not ended continue when a later entry reaches a scheduling point; an uncaught exception in a task, or a deadlock, ends the current entry and not the session.

```
> var xs = [1, 2, 3]
> xs.length
3
> xs.push("four")
check error: cannot use "four" (string) as int
```

# Implementation notes

This section is not normative. It describes the reference implementation.

The runtime is a single executable, written in Go. Each run goes through three phases: parsing into a syntax tree, checking, and execution by an interpreter that walks the tree. Values are represented by a Go structure that holds the actual type of the value and its data; structs are arrays of values whose field positions are given by their type, maps and objects are insertion-ordered hash maps. The checker records in the syntax tree the types that the interpreter needs, such as those of literals and variables. There is only one syntax tree for each generic function, in which these types can mention the type parameters: each call carries its type arguments, and replaces the parameters with them. The instances are created once and remembered, so that identical types are the same object. Memory is managed by the Go garbage collector. Each task runs in its own Go goroutine, but only one at a time: at each scheduling point, a task chooses the next one from a queue, wakes it up and stops. A blocking operation, such as reading a file, is executed by a separate goroutine, which does not touch Loch values; the task that needs it returns to the queue when it is completed. If the queue is empty and no task is waiting for something external, there is a deadlock. The body of an iterator function also needs a stack of its own, provided by the function `iter.Pull` of Go. The modules of the standard library are Loch files included in the executable, which declare the types of the functions, while most of the bodies are written in Go.

An executable created by `loch build` is a copy of the interpreter followed by a zip archive, which contains the source code of the modules and the resources. When it starts, the interpreter looks for an archive at the end of its own file; if there is one, it checks and executes the program that it contains.

# Appendix A: an example program

```
import (
  "std/errors"
  "std/json"
  "std/os"
)

type User struct {
  name string
  age int
  email ?string
}

fn (u User) greet() string {
  return "hi, I'm ${u.name} (${u.email ?? "no email"})"
}

// Untyped: items is dynamic.
fn count_adults(items) int {
  var n = 0
  for item in items {
    if item.age >= 18 { n++ }
  }
  return n
}

fn load_users(path string) []User {
  var data = json.decode(os.read_file(path)) // any: arrays and objects
  var users []User = []
  for item in data {
    users.push(User(item)) // object -> struct, checked
  }
  return users
}

var users []User = []
try {
  users = load_users("users.json")
} catch e errors.NotFoundError {
  println("users.json not found")
} catch e {
  println("invalid users.json:", e.message())
  os.exit(1)
}

for u in users { println(u.greet()) }
println("adults:", count_adults(users))

// A dynamic object, built on the fly.
var report = {total: users.length}
report.generated_by = "loch"
println(json.encode(report))

// Tasks.
fn square(n int) int { return n * n }

var tasks = [spawn square(1), spawn square(2), spawn square(3)]
var total = 0
for t in tasks { total += t.wait() }
println("sum of squares:", total) // 14
```

# Appendix B: implementation stages

This appendix is not normative. It suggests an order in which to build the interpreter, so that each stage produces a working language.

Stage | Content
--- | ---
1. Dynamic core | Lexer and parser, tree-walking interpreter without checker (annotations are parsed and ignored): `nil`, `bool`, `int`, `float`, `string`, arrays, objects and maps, variables, functions and closures, `if`, `for`, `switch`, `print`, modules as scripts.
2. Errors and tools | `throw`, `try`/`catch`, `defer`, run-time errors with stack traces, `std/errors`, built-in functions, REPL.
3. Data types | Structs and methods, interfaces, enums, type assertions and type switches, uniform function call syntax, imports of files and exports, conversions.
4. Checker | Static types, inference, optional types and narrowing, run-time checks at boundaries, definite assignment, strict mode.
5. Concurrency | Tasks with cooperative scheduling, `wait`, channels, `select`, `std/sync`, `std/time`.
6. Advanced features | Union types, iterator functions, metamethods, generics, `loch fmt`.
7. Speed | A faster interpreter, which translates the syntax tree of a program into functions of the implementation language (closures) before executing it.
8. Machine code | A JIT compiler for the functions and loops that only use numbers, arrays and structs, whose types are known to the checker.
