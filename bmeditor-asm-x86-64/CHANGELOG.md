# Changelog

Each version of the Assembly extension, newest first. The section of a
version becomes the notes of its release.

## 0.1.1

- `.asm-lsp.toml` is written into a project only when one of its assembly
  files is opened, not when asm-lsp is downloaded: projects without assembly
  no longer get the file. An existing one is kept.

## 0.1.0

- Initial release: CodeMirror GAS mode for `.s`/`.S` and NASM x86-64
  highlighting for `.asm`/`.nasm`.
- First-use approval popup before downloading asm-lsp on Linux and macOS.
- Windows x86-64 bundles asm-lsp.
- Language support only; no project template or build action.
