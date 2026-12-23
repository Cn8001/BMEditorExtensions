# Unreal Engine

What the C/C++ extension leaves out of an Unreal project. It is small and
works beside [bmeditor-c](../bmeditor-c), which it needs for C++: that one
keeps the source files, clangd, the Solution Explorer, Build, Run and the
debugger. This one takes only `.uproject` and `.uplugin` files, coloured
as the JSON they are.

## What it gives

Open the folder of a `.uproject` or a `.uplugin`: an Unreal menu shows in the top bar, and
an Unreal panel at the bottom.

- **C/C++ set up by itself**: the first time a project with C++ code opens,
  the settings the C/C++ extension needs go into its `.bmproj`, and the
  window reloads once. Debug (Ctrl+F5, or F5 before BMEditor 0.2.2) then builds the editor with your modules and
  debugs it with the project open. Settings you made stay as they are. Set
  Up C/C++ in the menu does it again, over what is there, and generates the
  project files first when they are missing. Turn it off in Settings.
  - On Windows: `<Project>.sln`, Development Editor, Win64.
  - On Linux and macOS: a `compile_commands.json` from Unreal Build Tool,
    `Build.sh` as the build command and the engine's `UnrealEditor` with the
    `.uproject` as the program.
- **A plugin on its own**: open the folder of a `.uplugin` that is in no
  project. The extension makes a small host project in its `Intermediate`
  folder, generates `compile_commands.json` beside the `.uplugin` and sets
  C/C++ up, so the engine's headers and symbols are found; Debug builds the
  plugin's modules and debugs the editor with them. The engine is the one
  of the plugin's `EngineVersion`, else the newest installed. On Windows
  this takes LLVM (clang-cl), which Unreal Build Tool writes the flags for.
  `compile_commands.json` holds paths of your computer: leave it out of git.
- **Attach Debugger**: finds the Unreal Editor or the packaged game that has
  this project open and attaches the C/C++ extension's debugger to it. With
  several, the Attach tab lists them.
- **Package**: AutomationTool's BuildCookRun with the platform,
  configuration, maps and output folder you pick, kept for each project. Its
  output goes to Output, and compile errors to Problems.
- **Generate Project Files**: the solution on Windows, and
  `compile_commands.json` elsewhere; after adding a class, for example.
- **New C++ Class**: the header and source from the engine's own templates,
  in the module and folder of the open file, `Public` and `Private` when the
  module has them.
- **Open in Unreal Editor** and **Play Standalone**.
- **Log**: `Saved/Logs/<Project>.log` as it is written, by level and text.

The engine is the one the `.uproject` names, found where Unreal's launcher
and version selector keep it. If it is not found, set its folder in Settings.

On Linux a debugger may attach only to programs it started, unless
`kernel.yama.ptrace_scope` is 0; the extension says so when that stops it.

## Building

```
npm install
bmx dev      # build for this system and install it in BMEditor
bmx check    # install it from a clean clone, as BMEditor does from git
bmx pack     # unreal-<version>.zip for every system
```
