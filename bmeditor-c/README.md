# BMEditor-C

A [BMEditor](https://github.com/Cn8001/BMEditor-Releases) extension.

## What it gives

- C and header highlighting, plus clangd completion, diagnostics and navigation.
- A compact project tree for C sources, headers, Makefiles and CMake files.
- Header completion for C standard headers, compiler-provided headers and
  project include folders, including kernel and OS SDK headers you configure.
- Per-project GCC settings for header folders, library folders, libraries,
  compiler/linker arguments and the output executable.
- A project Build action that invokes the configured C compiler over the
  project's `.c` sources.
- GDB debugging through BMEditor’s DAP debugger support for C files.

Configure compiler executable or path, include/link folders, libraries, arguments and output in
Project Settings › C. Include directories may be project-relative or absolute;
add kernel, Windows SDK or Linux headers there. Use compiler arguments such as
`-ffreestanding` and linker arguments such as `-nostdlib` for freestanding
targets. The extension does not assume that a hosted C standard library is
available to your project. The effective project settings are mirrored to
`.bmeditor-c.json` so clangd can read the same include paths as the GCC build.

## Setting up

Install GCC and clangd and make sure both are on the PATH visible to BMEditor.
The language server uses a temporary compilation database generated from the
project's `.c` files and configured include/compiler arguments. For cross
compilation, set the compiler to the toolchain executable's full path and
configure its target flags and header paths in Project Settings. When the
compiler supports GCC/Clang search options, its header and library search
directories are detected and shown in the C Project panel.

## Developing

```
npm install
bmx dev     # build for this system and install it in BMEditor, then reload the window
bmx check   # install it from a clean clone, as BMEditor does from git
bmx pack    # c-<version>.zip, for every system, to publish
```
