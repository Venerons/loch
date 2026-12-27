package interp

// maxCallDepth is much smaller in a browser: see the other definition. There, the
// generated WebAssembly code uses the stack of the browser, which is about 1 MB and
// cannot be extended. If a program exhausted it, the interpreter would stop at once.
const maxCallDepth = 400
