# How bmeditor-c is put together

One Go program, `bin/c-host`, and a Vue frontend. The editor starts
`c-host` twice: as the extension's backend, and with the argument `lsp` as
the language server of both C and C++ (one process; BMEditor 0.1.10 shares a
server between languages that name the same command).

```
frontend (Vue)              c-host (backend)                  c-host lsp
──────────────              ────────────────                  ──────────
Solution Explorer  ──call──▶ workspace, setConfiguration,     relays the editor ⇄ clangd,
toolbar, commands            build/run/stop, debugLaunch      restarts clangd on
jobs.ts  ◀──c/* notes──      writes the compile database ───▶ bmeditor/restart or a crash
inactive.ts ◀─ api.lsp.on ─────────────────────────────────── clangd's inactiveRegions
```

## The seam: providers

Everything about one project system is behind one interface,
`internal/provider.Provider`:

```go
type Provider interface {
	ID() string
	Detect(root string) int                       // how well it fits; 0 not at all
	Load(ctx, root, Options) (*model.Workspace, error)
	Commands(ctx, *model.Workspace, Options) ([]model.Command, error) // the compile database
	Build(*model.Workspace, Options, verb, target string) (model.Exec, error)
}
```

`internal/model` is the only shape the rest sees: the workspace, its
configurations, the Solution Explorer's items, the targets, a compile
command, and a command to run. Nothing outside a provider's package knows
what a `.vcxproj` or a CMake reply is.

| Provider | Package | Detect | Reads |
|---|---|---|---|
| `msbuild` | `internal/msbuild` | 40 (.sln of C++), 35 (.vcxproj) | .sln, .vcxproj, .props, .filters, .user, with a small MSBuild evaluator |
| `cmake` | `internal/cmake` | 32 (presets), 30 | CMakePresets.json; the File API reply after a configure |
| `make` | `internal/makeproj` | 25 | `make -n -B -k -w` (compiledb's way) |
| `compdb` | `internal/compdbproj` | 20 | a `compile_commands.json` at the root, as it is |
| `loose` | `internal/loose` | 15 (.bmeditor-c.json), 10 (sources) | the settings' compiler and folders |

`internal/providers.All` lists them; the highest score wins, ties to the
earlier, and the `system` setting names one outright.

## Adding Unreal

Unreal Engine is meant to be one more provider, with nothing else changed:

1. `internal/unreal`: `Detect` scores a folder with a `.uproject` above 40,
   so it wins over the `.sln` Unreal generates.
2. `Load` reads the `.uproject` and the modules' `*.Build.cs`; the
   configurations are Unreal's (Development Editor, DebugGame...).
3. `Commands` runs UnrealBuildTool with `-mode=GenerateClangDatabase` and
   reads what it writes; `compdb.Read` takes it as it is.
4. `Build` is UnrealBuildTool's (Build.bat / Build.sh) with the target,
   platform and configuration; problems from it are MSVC's or clang's,
   which `internal/build` reads already.
5. Add it to `providers.All`, and `"unreal"` to the `system` setting's
   options in `bmext.json`.

The frontend needs nothing: it shows any workspace the backend answers.

## The rest of the backend

- `internal/compdb` renders a `model.Unit` as GNU (`clang++ -x c++ ...`)
  or MSVC (`clang-cl --driver-mode=cl ...`) flags, and writes
  `compile_commands.json` only when it changed, under
  `<editor data>/extension-data/c/workspaces/<hash of the folder>/`. A
  command's flags over 2 KB go in a response file in `flags/`, one per
  distinct set, named by its content (`@flags/<hash>.rsp`): an Unreal
  module's hundreds of include folders are written once.
- `internal/msbuild` defers Unreal's engine project (UE5, in the Engine
  folder of a solution beside a `.uproject`): it is not in the database,
  and its files are read when the Solution Explorer opens it (the
  `projectItems` method, `provider.Deferring`).
- `internal/build` runs one command at a time (a build must not write the
  program a run holds) and reads gcc, clang, MSVC, MSBuild, CMake and make
  output as problems.
- `internal/debug` turns a target into gdb's or lldb-dap's launch.
- `internal/lsp` is the `lsp` mode. It starts clangd with the settings'
  flags (and `--query-driver` for the database's compilers), keeps the open
  documents, and on `bmeditor/restart` or a crash starts clangd again:
  requests in flight get an error answer, never silence, and the documents
  are opened again in the new clangd. It answers the editor's initialize
  at once (the editor waits ten seconds and never asks again): the
  compilation database, when the backend has not written it yet, is
  written beside clangd's start, and clangd starts again on it.
- `internal/clangd` installs LLVM's clangd release when the machine has
  none, its version and checksums fixed in the code. Meanwhile the `lsp`
  mode answers initialize with that clangd's capabilities
  (`installing.json`), requests as out of date, and `$/progress`; then it
  starts clangd as after a restart and tells the frontend
  (`bmeditor/clangdInstalled`).
- `cmd/c-host` is the backend's methods (`workspace`, `setConfiguration`,
  `setStartup`, `regenerate`, `build`, `rebuild`, `clean`, `configure`,
  `run`, `stop`, `debugLaunch`, `headers`, `format`) and the `c/started`,
  `c/output`, `c/problem`, `c/exit`, `c/workspace` notifications.

## Rules the frontend keeps

The editor's UI is shared with every extension, so:

- `register` is called once; every id starts with `c-`.
- The toolbar serves kinds `c` and `cpp`, and a folder of no kind only when
  it has a build system: another language's project with a stray `.c` keeps
  its own.
- `keydown` takes Alt+O in a C or C++ tab, and nothing else (Shift+Alt+F
  only on an editor that cannot format through clangd).
- Every CSS rule is under a `bmx-c` class, z-index stays below 40 (the
  editor's menus and dialogs), and nothing is `position: fixed`.

The frontend gives C and C++ Lezer's C++ grammar, over the stream grammar
the manifest names (which colours little and offers its keywords as
completions), with `Prec.high`. The script bundles `@lezer/cpp`,
`@lezer/lr` and `@lezer/common`; CodeMirror itself is the editor's.
`frontend/bundle.test.ts` runs the built script that way.

`frontend/contract.test.ts` and `frontend/css.test.ts` hold those, and
`bmext/conflicts_test.go` holds that no two extensions of this repository
claim the same file extensions, languages, debuggers or folders.
