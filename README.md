# Loch

Loch is an interpreted scripting language with a simple, Go-like syntax and gradual typing: type annotations are optional, and where they are present the program is checked before it runs.

```
type User struct {
  name string
  age int
}

fn (u User) greet() string {
  return "hi, I'm ${u.name}"
}

var users = [User{name: "ada", age: 36}, User{name: "alan", age: 41}]
for u in users {
  println(u.greet())
}
```

This is an educational project: a language built from scratch to learn how interpreters work. The interpreter is written in Go.

- The language is described in [SPEC.md](SPEC.md).
- The directory [examples](examples) contains some programs written in Loch.
- The implementation is in progress; see [CLAUDE.md](CLAUDE.md) for the architecture and the implementation stages.

## Building

```
go build ./cmd/loch
./loch run script.loch      # check and run a program
./loch check script.loch    # only check it
./loch build script.loch    # create an executable that contains it
./loch build -o app dir     # the same for dir/main.loch and all the files in dir
```

To try the language in a browser, without installing anything, create the playground: a web page that contains the interpreter, compiled to WebAssembly. It is a single file, which can be opened from the disk or published as it is.

```
go run ./playground         # create dist/playground.html
```

On ARM64 processors, with macOS or Linux, the interpreter translates the most used parts of a program to machine code while it is running. It makes calculations about ten times as fast, and the results are the same. To only interpret the program, use `loch run --no-jit script.loch`; for an executable created by `loch build`, set the environment variable `LOCH_JIT=off`.

An executable for another system needs the interpreter of that system, built from the same commit:

```
GOOS=linux GOARCH=amd64 go build -o dist/loch-linux ./cmd/loch
./loch build --runtime dist/loch-linux -o app-linux script.loch
```
