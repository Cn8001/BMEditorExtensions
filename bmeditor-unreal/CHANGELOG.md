# Changelog

## 0.1.0

- First version, for Unreal projects beside the C/C++ extension (0.3.2 or
  later).
- The C/C++ extension's project settings are filled in by themselves, so F5
  builds the editor and debugs it with the project open.
- A plugin in a folder of its own, without a project, finds the engine's
  symbols too, and F5 builds and debugs it.
- `.uproject` and `.uplugin` files are coloured as JSON.
- Attach Debugger to the running Unreal Editor or packaged game.
- Package the project, generate project files, make C++ classes from the
  engine's templates, open the Unreal Editor or play standalone, and follow
  the log.
