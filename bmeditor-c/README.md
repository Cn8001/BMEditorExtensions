# BMEditor C/C++

C and C++ for [BMEditor](https://github.com/Cn8001/BMEditor-Releases): open
the folder, and the extension reads its project system, shows it in a
Solution Explorer, gives clangd the exact compile commands of the
configuration you pick, and builds, runs and debugs the startup project.

## What it gives

- **Highlighting by the syntax** (Lezer's C++ grammar) under clangd's
  semantic colours: calls, declarations, types, macros, `const`.
- **IntelliSense from clangd**, one server for C and C++: completion,
  diagnostics, hover, go to definition, find references, rename, formatting
  with the project's `.clang-format`, and the lines an `#if` leaves out
  dimmed. Alt+O switches between a header and its source.
- **Project systems**, picked by what the folder has (or by Settings ›
  C/C++ › Project system):
  - **Solutions**: `.sln` with `.vcxproj` projects, read on any system:
    configurations and platforms, property sheets, `Directory.Build.props`,
    filters, NMake projects. An Unreal game's
    generated solution opens at once: the engine's project is read only
    when you open it in the Solution Explorer, and clangd reads the game's
    sources with the engine's headers, as Unreal Build Tool compiles them.
  - **CMake**, with `CMakePresets.json` and `CMakeUserPresets.json`:
    targets come from CMake's File API after a configure.
  - **Makefiles**: the compile commands come from `make -n`, so any
    Makefile works, recursive ones too; the programs it links are the
    targets.
  - **A folder of sources** without a build system: one call of the
    compiler you set, with the include and library folders you set.
- **Solution Explorer** beside the files: the configuration picker
  (Debug|x64, or a CMake preset), solution folders, projects, filters, the
  startup project in bold, Build, Rebuild, Clean, Set as Startup Project,
  Run and Debug on a project, and its properties under the tree. Settings ›
  C/C++ › Solution Explorer in a window of its own makes it a popup you can
  move to another screen.
- **Build, Run, Debug** in the top bar: Ctrl+Shift+B builds, F5 builds
  and runs, Ctrl+F5 builds and debugs with GDB (14 or newer) or LLDB (before
  BMEditor 0.2.2, F5 debugs and Ctrl+F5 runs). Compiler errors from gcc, clang, MSVC, MSBuild and CMake go to Problems.
- **Unreal Engine under LLDB**: reading every module's debug symbols took
  minutes and tens of GB, so in an Unreal project they are read on demand,
  and a breakpoint is looked for only in the module its file is built into
  (the nearest `*.Build.cs` above it). Settings › C/C++ › LLDB turns either
  off, says what to do with a file of no known module, and takes more module
  names for targets that name theirs another way. Write a function
  breakpoint as `RenderCore!FlushRenderingCommands` to look only in that
  module. A header's breakpoint is set in its own module and the game's, not
  in other engine modules that include it. This works through the
  extension's own LLDB debugger, not through a `debug.command` of the
  project's that starts lldb-dap itself.

The compilation database is kept in the editor's data folder, never in your
project, and so are the configuration and startup project you pick.

## Setting up

The extension needs BMEditor 0.1.10 or later.

IntelliSense and the Problems come from clangd (LLVM). When the machine has
none, the extension installs LLVM's own build of it the first time a C or
C++ file opens (Windows, macOS, and Linux on x86-64; about 30 to 120 MB),
and the status bar shows the download. A clangd you install yourself, or
name in Settings, comes first. Then install what your project builds with:

- Linux: `sudo apt install gdb make gcc g++ cmake ninja-build`.
- macOS: `brew install llvm cmake`, and the command line developer tools
  (`xcode-select --install`).
- Windows: the C++ build tools with MSBuild, CMake and clangd, or LLVM and
  CMake on their own.

Each tool is found on PATH and where its installer puts it; Settings › C/C++
takes a path for any of them.

## Developing

```
npm ci
make test   # the Go tests, then the frontend's
bmx dev     # build for this system and install it in BMEditor, then reload the window
bmx check   # install it from a clean clone, as BMEditor does from git
bmx pack    # c-<version>.zip, for every system, to publish
```

The end-to-end tests of clangd and CMake run when those are installed, and
skip otherwise; `ci/deps.sh` installs them on CI. See
[ARCHITECTURE.md](ARCHITECTURE.md) for how the parts fit, and how a project
system such as Unreal's is added.
