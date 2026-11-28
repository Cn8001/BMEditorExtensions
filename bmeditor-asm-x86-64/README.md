# bmeditor-asm-x86-64

Assembly language support for BMEditor, intended to work alongside C projects.
It does not create projects, build files, or invoke an assembler.

## What it gives

- CodeMirror's GAS mode for `.s`/`.S`, and NASM x86-64 highlighting for
  `.asm`/`.nasm`.
- Bundled asm-lsp completion, hover, references and navigation.
- `.asm`, `.nasm`, `.s` and `.S` file support.

## Setting up

The extension bundles asm-lsp for Linux x86-64, macOS x86-64/arm64, and
Windows x86-64; no separate language-server install is needed.

For NASM x86-64 projects, configure the language server in `.asm-lsp.toml`:

```toml
[default_config]
assembler = "nasm"
instruction_set = "x86-64"
```

asm-lsp locates its workspace from a `.git` directory, so the assembly files
should be inside a Git repository for language-server features to work.

The extension intentionally has no assembly project type or build action.
Assembly files can be included in a C project and built by that project's
existing toolchain.

## Developing

```
npm install
bmx dev
bmx check
bmx pack
```
