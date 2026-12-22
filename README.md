# BMEditor Extensions

Extensions for [BMEditor](https://github.com/Cn8001/BMEditor-Releases), a
desktop code editor. BMEditor can be downloaded from its
[releases page](https://github.com/Cn8001/BMEditor-Releases/releases).

## Extensions

| Extension | Description | Install URL |
|---|---|---|
| [bmeditor-asm-x86-64](bmeditor-asm-x86-64) | NASM x86-64 and GAS highlighting with bundled asm-lsp; no project or build system | `https://github.com/Cn8001/BMEditorExtensions/releases/download/bmeditor-asm-x86-64/latest/bmeditor-asm-x86-64.zip` |
| [bmeditor-c](bmeditor-c) | C and C++ with one clangd for both, a Solution Explorer (beside the files or in a window of its own) for .sln/.vcxproj (Unreal Engine games too), CMake presets and Makefile projects, configurations, Build, Run and Debug with GDB or LLDB. Needs BMEditor 0.1.10 | `https://github.com/Cn8001/BMEditorExtensions/releases/download/c/latest/c.zip` |
| [bmeditor-python](bmeditor-python) | Python with nothing to install first: basedpyright and Ruff, environments and packages with uv or pip, requirements.txt, run configurations (Django, Flask and FastAPI too), debugging with debugpy, pytest and unittest, and a profiler with a flame graph. Needs BMEditor 0.2.0 | `https://github.com/Cn8001/BMEditorExtensions/releases/download/python/latest/python.zip` |
| [bmeditor-web](bmeditor-web) | JavaScript, TypeScript, CSS, SCSS, Less, HTML, Svelte, Vue and SVG, each with its language server, and an image viewer panel | `https://github.com/Cn8001/BMEditorExtensions/releases/download/web/latest/web.zip` |
| [bmeditor-vim](bmeditor-vim) | Vim key bindings in every editor tab | `https://github.com/Cn8001/BMEditorExtensions/releases/download/vim/latest/vim.zip` |
| [bmeditor-csharp](bmeditor-csharp) | C# for Unity and UPM packages: language server, Solution Explorer (beside the files or in a window of its own), assembly graph, Inspector for .asmdef and package.json, Unity compile errors, .meta and GUID tools | `https://github.com/Cn8001/BMEditorExtensions/releases/download/csharp/latest/csharp.zip` |
| [bmeditor-powershell](bmeditor-powershell) | PowerShell with PowerShell Editor Services (completion, PSScriptAnalyzer, debugging) and cmd batch files with a language server of their own and F5 to run them | `https://github.com/Cn8001/BMEditorExtensions/releases/download/powershell/latest/powershell.zip` |
| [bmeditor-autocomplete](bmeditor-autocomplete) | Inline code suggestions in every language from a small model on your machine (llama.cpp with Qwen2.5-Coder, or Ollama) | `https://github.com/Cn8001/BMEditorExtensions/releases/download/autocomplete/latest/autocomplete.zip` |
| [bmeditor-hex](bmeditor-hex) | Files that are not text, such as executables, in hex: offsets, sixteen bytes a row, the bytes as characters, what a selection reads as, and editing in place | `https://github.com/Cn8001/BMEditorExtensions/releases/download/hex/latest/hex.zip` |
| [bmeditor-ascdii](bmeditor-ascdii) | Games made with the [ASCDII Engine](https://github.com/Cn8001/ASCDII-Engine): a Game view of the project's assets, Lua with the engine's API and Code Vision, Project Settings, a Console, and Play in the game's window or the engine's editor | `https://github.com/Cn8001/BMEditorExtensions/releases/download/ascdii/latest/ascdii.zip` |
| [bmeditor-mentor](bmeditor-mentor) | Your hold on a project while a coding agent writes it: the agent stops at the end of each step of its plan until you have seen what the step changed and approve; what changed since HEAD in units, with their risks; and plain-words search, symbol cards, flows and the package map, all from the compiler's view of the code | `https://github.com/Cn8001/BMEditorExtensions/releases/download/mentor/latest/mentor.zip` |
| [bmeditor-plantuml](bmeditor-plantuml) | PlantUML diagrams drawn as you type, in the editor as the HTML and OpenAPI previews are (BMEditor 0.1.12), in the bottom panel or in a window, by your own plantuml.jar or a PlantUML server | `https://github.com/Cn8001/BMEditorExtensions/releases/download/plantuml/latest/plantuml.zip` |
| [bmeditor-unreal](bmeditor-unreal) | What the C/C++ extension leaves out of an Unreal project: its settings filled in by themselves, attaching the debugger to the running editor or game, packaging, project files, new C++ classes and the log. Needs bmeditor-c | `https://github.com/Cn8001/BMEditorExtensions/releases/download/unreal/latest/unreal.zip` |

The [bmext](bmext) directory holds the extension format and SDK. See
[bmext/README.md](bmext/README.md) or
[Writing extensions](https://github.com/Cn8001/BMEditor-Releases/blob/master/docs/extensions.md).

## Installation

1. In BMEditor, open Extensions (Ctrl+Shift+X).
2. Enter the extension's install URL from the table above.
3. Reload the window when prompted.

These URLs always point to the latest version, and Update in BMEditor keeps
the extension up to date. Earlier versions are available on the
[releases page](https://github.com/Cn8001/BMEditorExtensions/releases), each
with its own install URL and release notes.

## Building

Building from source is needed only for development. Install `bmx`, the
extension tool in [bmext](bmext) (or download it from the
[latest release](https://github.com/Cn8001/BMEditorExtensions/releases/latest)),
then work in an extension's folder:

```
go -C bmext install ./cmd/bmx
cd bmeditor-vim
bmx dev     # build for this system and install it in BMEditor; reload the window
bmx check   # install it from a clean clone of its own files, as BMEditor does from git
bmx pack    # vim-<version>.zip for every system, as published
```

Building requires Node.js and Go. Each extension builds on its own, so it
can also live in a repository of its own; `bmx init` starts a new one.

## License

MIT. See [LICENSE](LICENSE).
