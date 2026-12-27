//go:build !js

package interp

// maxCallDepth is the maximum number of nested function calls. Without a limit,
// a function that calls itself forever would exhaust the memory available to
// the interpreter, which Go does not allow to handle as an ordinary error.
const maxCallDepth = 10_000
