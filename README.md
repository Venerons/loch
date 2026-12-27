# Loch

Loch is a scripting language with a Go-like syntax and gradual typing. Types are optional: where you write them, or where they can be inferred, mistakes are found before the program starts, and everywhere else values are checked while it runs.

**[Try it in the browser](https://venerons.github.io/loch/)**, or learn it with the **[tour](https://venerons.github.io/loch/tour/)**, without installing anything.

```
import "std/time"

type User struct {
  name string
  email ?string // it can be nil
}

fn (u User) contact() string {
  return u.email ?? "nobody knows how to reach ${u.name}"
}

fn load(id int) User {
  time.sleep(0.1) // a slow request
  if id == 3 { throw NotFound{id} }
  return User{name: "user ${id}", email: if id == 1 { "one@example.com" } else { nil }}
}

type NotFound struct { id int }
fn (e NotFound) message() string { return "there is no user ${e.id}" }

// The three requests wait at the same time.
var tasks = [spawn load(1), spawn load(2), spawn load(3)]
for task in tasks {
  try {
    println(task.wait().contact())
  } catch e NotFound {
    println("error:", e.message())
  }
}
```

```
one@example.com
nobody knows how to reach user 2
error: there is no user 3
```

This is an **educational project**: a language built from scratch, in Go and without dependencies, to learn how programming languages are implemented. It is complete enough to write real programs, but it is not meant for production, and it can still change in incompatible ways.

## Features

- Gradual typing with inference, optional types without null pointer errors, union types, generics, interfaces, and a strict mode that requires types everywhere
- Structs with methods, enums, arrays, insertion-ordered maps, dynamic objects, closures and string interpolation
- Exceptions with `try` and `catch`, `defer`, and stack traces
- Tasks and channels, with cooperative scheduling: no data races, and deadlocks are detected
- Iterator functions with `yield`, and metamethods to define operators
- A standard library for files, JSON, dates, text, random numbers and command-line programs
- One command to run, check and format programs, to try the language interactively, and to create executables that need no installation

## Getting started

Download the archive for your system from the [latest release](https://github.com/Venerons/loch/releases/latest). It contains a single executable, which needs no installation.

System | ARM64 | AMD64
--- | --- | ---
macOS | [loch-macos-arm64.tar.gz](https://github.com/Venerons/loch/releases/latest/download/loch-macos-arm64.tar.gz) | [loch-macos-amd64.tar.gz](https://github.com/Venerons/loch/releases/latest/download/loch-macos-amd64.tar.gz)
Linux | [loch-linux-arm64.tar.gz](https://github.com/Venerons/loch/releases/latest/download/loch-linux-arm64.tar.gz) | [loch-linux-amd64.tar.gz](https://github.com/Venerons/loch/releases/latest/download/loch-linux-amd64.tar.gz)
Windows | [loch-windows-arm64.zip](https://github.com/Venerons/loch/releases/latest/download/loch-windows-arm64.zip) | [loch-windows-amd64.zip](https://github.com/Venerons/loch/releases/latest/download/loch-windows-amd64.zip)

The executables are not signed, so macOS refuses to open one that was downloaded with a browser. Download it from the terminal instead, for example on a Mac with an Apple processor:

```
curl -L https://github.com/Venerons/loch/releases/latest/download/loch-macos-arm64.tar.gz | tar xz
./loch-macos-arm64/loch version
```

To build Loch from the source code, you need [Go](https://go.dev/dl/) 1.27 or later:

```
git clone https://github.com/Venerons/loch.git
cd loch
go build ./cmd/loch
./loch run examples/maze/main.loch solve examples/maze/small.txt
```

Command | What it does
--- | ---
`loch` | starts an interactive session
`loch run script.loch` | checks and runs a program
`loch check --strict script.loch` | only checks it; with `--strict`, all the types must be known
`loch fmt script.loch` | rewrites it in the canonical format
`loch build script.loch` | creates an executable that contains the program and the interpreter
`loch help` | shows all the commands and options

### In the browser

The [playground](https://venerons.github.io/loch/) is a web page that contains the interpreter, compiled to WebAssembly, and some examples. The [tour](https://venerons.github.io/loch/tour/) explains the language one step at a time, with programs to change and run; it is being written, and only has the first three chapters. Each page is a single file, which can also be created and opened from the disk:

```
go run ./playground         # create dist/site/index.html and dist/site/tour/index.html
```

### Executables for other systems

An executable for another system needs the interpreter of that system. The two interpreters must have the same version, so download them from the same release, or build them together:

```
go build ./cmd/loch
GOOS=linux GOARCH=amd64 go build -o dist/loch-linux ./cmd/loch
./loch build --runtime dist/loch-linux -o app-linux script.loch
```

## Learning more

- [SPEC.md](SPEC.md) is the specification of the language and of its standard library, with many short examples.
- [examples](examples) contains real programs: a [list of things to do](examples/todo), a [generator of web sites](examples/site), a [summary of GitHub issues](examples/issues), a [path through a maze](examples/maze), and an [interpreter for another language](examples/tiny).
- [CLAUDE.md](CLAUDE.md) describes the architecture of the implementation, the reasons for the main decisions, and the rules for those who work on it.

## How it works

A program goes through a lexer, a parser and a type checker. A resolver then decides where each variable will be, and the syntax tree is translated into Go closures, which execute the program.

On ARM64 processors, with macOS or Linux, the functions and loops that only use numbers, arrays and structs are also translated to machine code while the program is running. This makes calculations about ten times as fast, and the results are the same. To only interpret a program, use `loch run --no-jit script.loch`; for an executable created by `loch build`, set the environment variable `LOCH_JIT=off`.

To run the tests, use `go test ./...`. The programs in [benchmarks](benchmarks) measure the speed of the interpreter, and [compare it](benchmarks/compare) with other languages.

## License

Copyright 2026 Daniele Veneroni. Loch is distributed under the [Apache License 2.0](LICENSE).

The interpreter, the executables created by `loch build` and the playground also contain parts of Go, which has [its own license](licenses/go.txt). Whoever distributes them must include both texts: `loch version --licenses` prints them, and the playground shows them.
