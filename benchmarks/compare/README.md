# Comparison with other languages

Twelve small programs, written in the same way in Loch, Lua, JavaScript (for Node.js and Bun) and Python. All the languages are executed in the same Linux container. From the root of the repository:

```
docker build -f benchmarks/compare/Dockerfile -t loch-compare .
docker run --rm loch-compare > results.json
```

It takes about three minutes, during which the computer should do nothing else. The best times are printed while the programs are executed, and `results.json` contains all the measurements: the time of the first execution, the best time, the peak memory and the time needed to start. The programs must all give the same result, otherwise the comparison stops.

To measure only some programs, add their names: `docker run --rm loch-compare nbody fib`.

The versions of the other languages are in the [Dockerfile](Dockerfile), and must be updated by hand.

Program | What it measures
--- | ---
`fib` | function calls
`loop` | arithmetic with integers
`mandelbrot` | arithmetic with floats
`nbody` | reading and writing the fields of structs
`sieve` | reading and writing the elements of a large array
`matrix` | arrays of arrays
`trees` | creation of many small structs, and methods
`maps` | maps with strings as keys, and interpolation
`strings` | functions of the library for strings
`sorting` | sorting numbers, and structs by a field
`closures` | functions passed to `map_all`, `filter` and `reduce`
`generators` | an iterator that uses another one

`loch-nojit`, `node-nojit` and `bun-nojit` are the same interpreters without their just-in-time compiler. They show how much of the difference comes from it. That of Loch is a prototype, which exists only for arm64: on the other processors, `loch` and `loch-nojit` are the same.
