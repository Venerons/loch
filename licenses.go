// Package loch only contains the texts of the licenses, which "loch version
// --licenses" prints. It is in the root of the repository because a Go package can
// only include the files in its own directory and in those it contains.
package loch

import _ "embed"

//go:embed LICENSE
var License string

// GoLicense is the license of Go. Every executable contains the runtime and the
// standard library of Go, which can only be distributed together with it.
//
//go:embed licenses/go.txt
var GoLicense string
