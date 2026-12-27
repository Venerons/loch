# Loch

Loch is an interpreted, gradually typed scripting language with a Go-like syntax. This repository contains its reference implementation, written in Go.

The project is **educational**: the owner builds it to learn how programming languages are implemented. It is not meant for production use, but it should become as complete as possible. Favor clear, readable code over clever or fast code, and explain non-obvious techniques in comments.

## Source of truth

- [SPEC.md](SPEC.md) is the language specification and the source of truth for every language decision. Read the relevant sections before implementing a feature.
- If the implementation reveals a gap, an ambiguity or a mistake in the spec, do not silently diverge: update SPEC.md in the same change and point it out to the owner.
- The design decisions below were discussed at length. Do not reopen them unless the owner asks.

## Language

- Everything in the repository is in **English**: code, comments, identifiers, commit messages, documentation, and the interpreter's error messages.
- The owner writes in Italian: reply to them in Italian.

## Technology

- Go 1.27, standard library only. Ask before adding any external dependency.
- Keep the code `gofmt`-formatted and `go vet`-clean.

## Architecture

```
cmd/loch/          the loch command: run, check, build, fmt, version, REPL
internal/token/    token kinds and source positions
internal/lexer/    source text -> tokens (including semicolon insertion and string interpolation)
internal/ast/      syntax tree
internal/parser/   tokens -> syntax tree
internal/loader/   reads all the modules of a program before its execution
internal/bundle/   puts a program and the interpreter in one executable, for loch build
internal/interp/   interpreter, run-time values, tasks, channels, iterators, and the Go code of the standard library (std_*.go)
internal/types/    static types and the relations between them (assignability, conversions, members)
internal/checker/  static checker: verifies all the modules of a program before its execution
internal/jit/      translates some functions and loops to machine code, for the interpreter
internal/resolver/ decides where each variable of a module will be, before the module is executed
internal/format/   canonical format of the source code, for loch fmt
internal/stdlib/   standard library modules, as .loch files that declare the functions implemented in internal/interp
testdata/          Loch test scripts with expected output
licenses.go        includes in the interpreter the licenses that must accompany it: LICENSE, and that
                   of Go in licenses/
examples/          real programs written in Loch, one for each directory
playground/        two web pages that execute Loch programs in the browser, the playground and a
                   tour of the language: a command that assembles them, with their files (web/),
                   the examples and the lessons (tour/), which are Loch programs too
benchmarks/        a Loch program that measures the speed of the interpreter
                   (compare/ compares it with other languages, with Docker)
```

The checker records the types that it finds in the fields `Static` of the syntax tree, and the interpreter relies on them: a program must always be checked before it is executed. Both use the types of `internal/types`.

Variables are never looked up by name at run time: the resolver, which the interpreter calls before executing each module, records an `ast.Location` for each name. A call has a `frame` with its variables, by index. The frame of a call that has ended is used again by the next calls of the same function, so nothing can refer to it afterwards: the variables that an inner function uses are in cells of their own, which are created again whenever the declaration is executed, and at each iteration of a `for` with three parts; a function carries the cells it uses. The variables of a module are in its `namespace`, where they are missing until their declaration is executed.

The syntax tree is not visited during the execution. The functions `translate...` turn each node into a Go closure that, given a frame, evaluates the expression (`evaluator`) or executes the statement (`executor`). What can be found out in advance must be done by the first, and not by the closure. The body of a function is translated when it is called for the first time, so that what a program does not use costs nothing. A call becomes an `invocation`, with the arguments already in the frame of the function.

Where the checker knows the types, the operations are direct (`direct.go`). It records in `Binary.Operands` and `Update.Operands` the type of an operation between predeclared types, and in `ObjectType` the type of `x` in `x.name` and `x[key]`. The operands are then computed by functions that return an `int64`, a `float64`, a `string` or a `bool` instead of a `Value`, and the position of a field is found by the translation. `Index.KeyType` tells when the index of an array is an integer: reading and assigning an element, and the statement `xs.push(x)`, are then direct too. So is the update of a field or of an element of an array, as in `p.x += 1` and `xs[i] += 1`, if the place and the operation are both `int` or both `float`. Local variables and literals, which are most of the operands, are read without calling another function. The general operations, which examine the values, remain for the dynamic code, the generic functions and the declared types, and the results must be the same.

The functions implemented in Go are either a `nativeFunction`, which receives and returns slices, or a `fixedFunction`, which has at most three arguments and one result and needs no slices (`library.go`). A call to the latter is direct when it is certain which function is called: `Call.Native` tells it for the predeclared functions and those of the standard library, and `ObjectType` for the methods that all the arrays or all the maps have, such as `xs.get(i)`. In the other cases, for example if the function is used as a value, it is converted to a `nativeFunction`. In the interactive session, the checker does not record any of these types and functions, because a later entry can declare a name again with another type (`Checker.inSession`): all the operations are the general ones. When a new function of the standard library is likely to be called in a loop, make it a `fixedFunction`.

The functions that are worth it do not remain closures: the package `jit` translates them to machine code, when they are called for the first time. So does a loop with many iterations, also in the middle of its execution and in a function that cannot be compiled. This only happens on ARM64 processors, with macOS or Linux: elsewhere, in the interactive session and with `loch run --no-jit`, everything is interpreted, with the same results. Only the code whose types are all known to the checker can be compiled, and only if they are `int`, `float`, `bool`, arrays and structs (also optional): what is supported is in the description of the package, `internal/jit/jit.go`, and `LOCH_JIT=trace` tells why a function was not compiled. The generated code does not handle errors: it gives them back to the interpreter, with the values of the variables, so messages and stack traces are the same. It depends on how Go works: on the layout of `Array`, `Struct` and `Value`, which the interpreter describes with `unsafe.Offsetof`, and on the garbage collector, which does not know its references. `internal/jit/references_arm64.go` explains how the objects are kept alive. Whoever adds an operation that replaces a reference to an object must first read it.

Run-time values are a Go struct that carries the value's actual type and its data. A value entering a typed place (variable, parameter, result, field, element) goes through `store`, which checks it and widens numbers. The arrays of `int`, `float`, `byte` and `bool` contain only the data of their elements, 8 bytes each, and the others contain whole values. Only `array.go` knows how the elements of an array are stored: the other files use the methods of `Array`. Structs are slices of values in the order of the fields of their type; maps and objects are insertion-ordered hash maps, with separate Go maps for the keys that are strings or integers, which are faster. Memory is managed by the Go garbage collector.

## Implementation stages

Follow SPEC.md, Appendix B. Each stage must leave a working interpreter with passing tests.

1. **Dynamic core**: lexer, parser, tree-walking interpreter without the checker (type annotations are parsed and ignored); `nil`, `bool`, `int`, `float`, `string`, arrays, objects and maps, variables, functions and closures, `if`, `for`, `switch`, `print`, modules as scripts.
2. **Errors and tools**: `throw`, `try`/`catch`, `defer`, run-time errors with stack traces, `std/errors`, built-in functions, REPL.
3. **Data types**: structs and methods, interfaces, enums, type assertions and switches, uniform function call syntax, imports of files and exports, conversions.
4. **Checker**: static types, inference, optional types and narrowing, run-time checks at boundaries, definite assignment, strict mode.
5. **Concurrency**: tasks (`spawn`, `wait`) with cooperative scheduling, channels, `select`, `std/sync`, `std/time`.
6. **Advanced features**: union types (before generics, whose constraints use them), iterator functions, metamethods, generics, `loch fmt`.
7. **Speed**: a faster interpreter, based on closures.
8. **Machine code**: a JIT compiler for the code whose types are known.

Stage 7 translates each node of the syntax tree once into a Go function (a closure) that executes it, instead of examining the node each time. The owner chose closures over a bytecode VM: the prototypes had the same speed, because the gain comes from knowing positions and types in advance, and closures need less code, with exceptions, `defer` and iterators still based on those of Go. There is only one interpreter, which was transformed a part at a time without changing the language:

1. positions of variables instead of names;
2. expressions and calls translated to closures;
3. statements, after which the old code is deleted;
4. direct operations where the checker knows the types, such as two `int` operands;
5. combined operations, only where the benchmarks show a benefit: operands that are local variables or literals, and the update of a local `int`.

The result is that `fib` is 6 times as fast as before, and `loop` more than 30 times. After a change to the interpreter, run `loch run --no-jit benchmarks/main.loch` and compare the times with those of the previous version, on the same computer. The start of the interpreter must continue to take only a few milliseconds. These optimizations were tried and rejected, because they gained too little for the code they need: remembering the last method found by each call, a separate path for the calls of a plain name, an `if` without `else` as a special case, passing positions by pointer, an `outcome` without the text of the label, a `Value` of 24 bytes instead of 32, which requires `unsafe`, reading the numbers of an array without creating a `Value`, and storing the elements of type `byte` and `bool` in one byte, which only saves memory and makes small arrays of all types slower to create.

`cmd/loch/default.pgo` is a profile of the benchmarks, which `go build` uses by itself to optimize the interpreter (profile-guided optimization). It is not necessary to update it at every change: an old profile only makes the optimization less effective. To create it again, after important changes to the interpreter, run this command from the root of the repository. `-trimpath` makes the paths of the source files independent of the computer, and `LOCH_JIT=off` is necessary because the profile must describe the interpreter, which does very little if the benchmarks are compiled.

```
LOCH_JIT=off go test ./cmd/loch -trimpath -run '^$' -bench Interpreter -benchtime 5x -o /dev/null -cpuprofile cmd/loch/default.pgo
```

Stage 8 is based on closures too: they remain the only complete implementation, and the machine code is an addition for the simplest and most frequent operations. It has no intermediate representation: `compiler_arm64.go` visits the syntax tree and writes the instructions. A second architecture (amd64, or WebAssembly) would first require separating the two things. Not compiled yet: the creation of arrays, the addition of objects to an array, the replacement of an object in another one, strings, maps and functions with `try`. Allocating many structs together, as an array, was tried and rejected: it is faster, but the garbage collector could not release them one at a time, and the memory of some programs grew without limit.

**Current status:** all the stages completed, and the planned modules of the standard library: `std/errors`, `std/sync`, `std/time`, `std/math`, `std/random`, `std/strings`, `std/arrays`, `std/os`, `std/io`, `std/json`, `std/fmt` and `std/cli`. Update this line when something is added.

## Key design decisions

- **Gradual typing.** Annotated or inferred code is checked before execution; unannotated code has the dynamic type `any` and is checked at run time. Values of type `any` flowing into typed variables are checked at run time (shallow check). `--strict` reports every implicit `any`.
- **nil** exists only in `any` and in optional types `?T`, with narrowing and the operators `??` and `?.`. Typed variables must be initialized (definite assignment for locals). No implicit zero values. The fields that can be `nil` may be omitted in struct literals and in the objects converted to structs.
- **Unions** `A | B` are static types only, like interfaces: values keep their actual type. No `nil` member (`?(A | B)`), no arithmetic, never inferred; only an `alias` can name a union. An incomplete type switch is not an error by itself.
- **Generics** `fn f[T ordered](x T) T`, `type Stack[T any] ...`: instances are real types at run time (`Stack[int]` is not `Stack[string]`, and there is no conversion between them). A body is checked once, where it is declared, with only what the constraint guarantees: `any`, `comparable`, `hashable`, `ordered`, `number`, an interface or a union. `any` satisfies every constraint. Type arguments are inferred only from the arguments of a call. The interpreter keeps one syntax tree per generic function, and each call carries its type arguments.
- **Type tests**: `x is T`, without conversion of numbers. They narrow variables and parameters like `!= nil`: to `T` where they are true, and to the other members of a union where they are false. For fields and elements use `v, ok := x.(T)`, and a type switch for many cases. There is no `is not`: write `!(x is T)`.
- **Optional chains**: `x?.f`, `x?.[i]` and `x?.(args)` skip the whole rest of the chain if `x` is `nil`, as in JavaScript. A type assertion is not part of the chain. They cannot be assigned to or follow `spawn` and `defer`, do not narrow `x`, and do not hide an index out of range. In the syntax tree, an `OptionalChain` contains the rest of the chain, where the node `Present` stands for the object.
- **Conditions must be `bool`**: there is no truthiness.
- **If expressions**: `var s = if n == 1 { "" } else { "s" }`. Each branch contains only an expression, `else` is required, and parentheses are necessary to use it as an operand. The context gives the type; otherwise it is that of the branch to which all the others are assignable, and an error if there is none (never an implicit `any`).
- **Numbers**: only `int` (64-bit, wrapping), `float` (64-bit) and `byte`, with implicit widening `byte` -> `int` -> `float`.
- **Strings**: immutable UTF-8 bytes; `s[i]` is a byte, `for c in s` yields one-character strings; interpolation with `"${expr}"`.
- **Data**: arrays `[]T`, maps `map[K]V` (insertion-ordered), dynamic objects (`object` = `map[string]any`, with dot access), and declared structs. Structs, arrays and maps are reference types. `xs[i]` throws an `IndexError` if the index is out of range, while `xs.get(i)` returns `nil`, like `m.get(k)`. There are no pointers, no fixed-size arrays and no constants.
- **Errors**: exceptions with `throw` and `try`/`catch` (multiple typed `catch` clauses), thrown values must implement `error` (`message() string`); block-scoped `defer` replaces `finally`. `errors.Failure` is an alias for the union of the errors that can also happen in a correct program (files, data, `errors.new`, expired time limits): programs catch it to show only the message, while the other errors reveal a mistake and end the program with a stack trace.
- **Concurrency**: `spawn f()` is an expression that yields a `task[T]`; `t.wait()` returns the result or rethrows the task's exception. An uncaught exception terminates the program if `spawn` was used as a statement; if the task was kept but never waited for, it is reported when the program ends. Channels (`channel[T](capacity)`, with methods `send`, `receive` and `close`) are for streams of values, and `select` waits on several of them. Tasks are scheduled cooperatively: only one runs Loch code at a time, switching only at blocking operations. A deadlock terminates the program and cannot be caught.
- **Iterators**: a function that contains `yield` returns an `iter[T]` or `iter[K, V]`. A `for` statement always closes its iterator when it ends, which executes the deferred calls of the body as if its `yield` were a `return`; with `next`, the program calls `it.close()`. The body runs in the task that advances the iterator.
- **Metamethods**: `__compare` (all the comparisons) or `__eq`, never both, and such types cannot be keys of a map. They cannot redefine an operation that the type already has, except `__tostring` and the equality of structs, arrays and maps, and are not inherited by embedding. `ordered` accepts types with `__compare`; for the other operators, a constraint is an interface such as `interface { __add(other T) T }`.
- **Durations** are `float` numbers of seconds, with units in `std/time` (`5 * time.minute`); there is no duration type. **Moments** are `float` numbers of seconds since 1970 in UTC, like the results of `time.now()`; there is no type for them either.
- **Dates**: `time.Date` is a day and `time.DateTime` a moment on a calendar and a clock, with its offset from UTC. Both have `moment()`, and `__compare`. Texts follow a subset of ISO 8601, not RFC 3339, and have their own parser: a time without an offset is rejected. The only time zones are UTC and that of the computer, and there are no format strings.
- **Standard library**: the functions are declared in `internal/stdlib/*.loch`, with their types and documentation but without a body, which is written in Go in `internal/interp/std_*.go`, under the name `function` or `Type.method`; only the standard library can omit the body. Two modules never export the same name, because uniform function call syntax requires `import .` (`contains` is for strings, `has` for arrays). A function that finds nothing returns `nil`, not `-1`; one that modifies its argument returns nothing (`sort`), and its counterpart returns a copy (`sorted`); invalid arguments throw `errors.ArgumentError`. A conversion that fails always throws `errors.ConversionError`, with the path of the part that is wrong (`[41].labels[1]: ...`). `std/os` has no `File` objects: `file_lines` returns an iterator, which `for` always closes. Go code that waits for something external runs in `scheduler.await`, so that the other tasks can proceed. `std/arrays` has no `sum`, `smallest` and `largest`: use `reduce`, or `min(xs[0], xs...)`. The program has only one generator of random numbers, used by `std/random` and `std/arrays` (`shuffle`, `random_item`), and `random.seed` makes them repeatable.
- **Command line**: `std/cli` describes a program with nested `Command` structs, like Cobra, and `cli.run` reads the arguments, writes the instructions, handles the errors and sets the exit status. The commands receive an `object`, and not a struct, because commands with different types could not be in the same array. The options of a command also apply to the commands it contains, so there is no separate concept of common options. The description is verified at each execution, to find its mistakes at once. `run` is written in Loch, and the rest in Go. There is no shell completion and there are no configuration files.
- **Modules**: one file is one module; `import "std/..."` and `import "./file"`; top-level `export`; top-level statements run on first import. The names declared by a file hide those imported with `import .`, in the whole file.
- **Executables**: `loch build` appends a zip archive with the source code of the modules to a copy of the interpreter, which looks for it when it starts. For a file, only the imported modules are included; for a directory, whose main module is `main.loch`, also all its files that are not hidden, which are listed. The program reads them with `os.read_resource`, whose paths are relative to the directory of the main module also with `loch run`; the other functions of `std/os` never look inside the executable. There is no manifest. With `--runtime`, the interpreter is the `loch` executable of another system, which must have the same version: Go records it, with the system, in all the executables. On macOS such a file works but cannot be signed again, because the archive is outside the Mach-O format.
- **Syntax**: braces with automatic semicolon insertion, as in Go, except that a line beginning with `?.`, or with a period and a name or `(`, continues the previous one; one keyword per concept (`fn`, `bool`, `string`): `type A T` creates a new type, `alias A = T` gives another name to a type. Keywords can be the names of fields and map entries. In struct and map literals, `{x, y}` stands for `{x: x, y: y}`.
- **Formatting**: Loch code (examples, test scripts, `loch fmt` output) is indented with two spaces, and `case` clauses are indented inside `switch` and `select`. `loch fmt` works on tokens, not on the syntax tree: it only changes white space and redundant semicolons, never splits or joins lines, and never changes comments and literals. The format has no options; `--check` only lists the files to format. This does not apply to the Go sources, which follow `gofmt`.

Rejected alternatives, not to be reintroduced: fallible functions (`!T`, `try` expressions, `fail`), `panic`/`recover`, `finally`, `pub`, `const`, pointers, fixed-size arrays, multiple integer widths, significant whitespace, `async`/`await`, the `go` keyword and the term "goroutine" for Loch tasks, the `<-` operator, the `chan` keyword, `WaitGroup` (an array of tasks is enough), tasks that run in parallel (cooperative scheduling excludes data races), methods with their own type parameters (use a function), generic declarations inside functions, `__lt` and `__le`, the method `sort` of arrays (algorithms belong to the standard library), the built-in functions `make` and `close`, truthiness, `when`, the ternary operator `a ? b : c` (use an if expression).

## Testing

- `go test ./...` must pass after every change.
- Unit tests live next to the code they test (`lexer_test.go`, `parser_test.go`, ...).
- Language behavior is tested with Loch scripts in `testdata/`, run by a Go test that executes each script and compares its output with expectations written as comments in the script itself:

```
println("hello") // expect: hello
println(1 / 0)   // expect runtime error: DivisionError
var x int = "a"  // expect check error: cannot use
```

  `// expect: TEXT` matches one line of standard output, in order. `// expect runtime error: TEXT` and `// expect check error: TEXT` match a substring of the error message, and the error must occur on that line. A script can expect several check errors, one for each line, and must then expect all of them. Modules that are only imported by other scripts go in directories named `lib`, which the test does not execute. Scripts in directories named `strict` are checked in strict mode. Each script receives as its argument, `os.args()[0]`, the path of an empty temporary directory, for those that create files. The comments `// input: TEXT` are the lines of its standard input, and what it writes to standard error is part of the output to compare.
- Every new language feature comes with test scripts, including the error cases. A Go test verifies that all the scripts are in the canonical format: run `loch fmt` on them. The standard library is tested by the scripts in `testdata/library`.
- The machine code must give the same results as the interpreter. All the scripts are also executed after compiling everything possible, and with `LOCH_JIT=verify`, which often stops the code and destroys the addresses that the compiler has not declared as references. `TestGeneratedPrograms` compares the two on random programs. After a change to the package `jit`, add what is new to the generator (`internal/interp/generator_test.go`), and execute thousands of programs: `go test ./internal/interp -run Generated -programs 5000 -seed 1000`. Then verify that the tests are useful: they must fail if a mistake is introduced on purpose.
- The programs in `examples` show how Loch is meant to be written, and put it to the test. `cmd/loch/examples_test.go` runs them in strict mode. When something in the language makes them awkward, do not hide it with a workaround: tell the owner.
- `cmd/loch/examples_test.go` also verifies that the benchmarks work, but not their times.
- `.github/workflows/main.yml` executes the tests on GitHub, on Linux (AMD64 and ARM64), macOS and Windows, at each push to `main` and for each pull request. It publishes the playground and the tour on GitHub Pages only when a tag is pushed, or when it is started by hand on `main`. Windows is not a main target: its failures do not stop anything, and need not be fixed. It does nothing while the repository is private.
- New syntax must also be formatted correctly: add it to the tests of `internal/format`.

## Error messages

Errors reported by the interpreter have the form `file.loch:line:column: message`, and run-time errors include the error type (for example `TypeError`) and a stack trace.

## Versioning

- The language and the interpreter share one version number: SPEC.md and the implementation change together.
- Versions follow semantic versioning and are git tags with a `v` prefix. The tag is the only source of the version: `go build` records it in the executable, and `loch version` prints it. Never write a version number in the code.
- A release with new features or performance improvements increases the minor version (`v0.8.0`, `v0.9.0`, ...). The patch version increases only for a release that contains nothing but bug fixes (`v0.8.1`). Up to `v0.7.5` the rule was different: the minor version was the number of the last completed stage, and everything else increased the patch version. While the version is `0.x`, incompatible changes are allowed. `v1.0.0` is released when the owner declares the language stable.
- When a tag is pushed, and the tests pass, the same workflow publishes the site, and creates a release on GitHub with the executables for all the systems (`.github/release.sh`). Its description is that of the tag.
- There is no changelog: each tag is annotated with a short description. Create or push tags only when the owner asks.

## Git

- Commit messages in English, in the imperative mood, with a short summary line ("Add lexer for string literals").
- Make small commits, one feature or fix each. Commit or push only when the owner asks.
