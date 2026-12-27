# Roadmap

Work that has been discussed but not started, in the order in which it is planned. The stages of the implementation, which are complete, are in [SPEC.md](SPEC.md), Appendix B.

## 1. An extension for VS Code

A new command, `loch lsp`, answers the editor with the [Language Server Protocol](https://microsoft.github.io/language-server-protocol/), which other editors use too, such as Neovim, Zed and Helix. It is written in Go, with the standard library only, and uses the existing checker and formatter. The extension is a thin layer of JavaScript that starts it.

Executing `loch check` whenever a file is saved would be simpler, but it cannot see the text that has not been saved, nor give types and suggestions.

Step | Result | Main work
--- | --- | ---
1 | Colors, comments, brackets and indentation | A grammar, with a test that compares its keywords with those of `internal/token`.
2 | Mistakes shown while typing, and formatting | `loch lsp`. The loader must read the text in the editor instead of the file, if it is open. An option enables strict mode.
3 | Type and documentation under the pointer, go to definition, outline of the file | The checker must record the declaration to which each name refers, also in the standard library.
4 | Suggestions after a period, and the parameters of calls | The parser must continue after a syntax error, while now it stops at the first one: the code being written is almost always incomplete.
5 | A button that runs the file, and a package in the releases | The workflow creates a `.vsix` file.

Steps 1, 2, 3 and 5 are useful by themselves, and can be released first. Step 4 is the hardest, and can follow.

Proposed choices, to be confirmed before starting:

- **No dependencies.** The official library `vscode-languageclient` requires npm and a build step. A small client of our own avoids both, and could be replaced by the library without changing the server.
- **The same repository**, in the directory `editors/vscode`, so that the extension and the language change together.
- **Distribution** as a `.vsix` file in the releases, to be installed by hand. The Marketplace requires a publisher account, and can be added later.

Go tests can verify the server. How the extension looks and behaves in VS Code must be tried by hand at the end of each step.

## 2. Machine code for AMD64

The JIT compiler only supports ARM64, and writes the instructions while it visits the syntax tree. A second architecture first requires an intermediate representation, which separates the translation of the program from the instructions of the processor.

## 3. Machine code in the browser

A prototype of the JIT compiler for WebAssembly, to find out whether it is worth it for the playground. It depends on the intermediate representation too.
