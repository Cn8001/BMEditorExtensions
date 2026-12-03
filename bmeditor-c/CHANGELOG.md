# Changelog

## 0.2.0

- C/C++: the extension now serves C++ too, as Visual Studio and Rider do.
  Its id stays `c`, so installs and projects keep working.
- One clangd for C and C++, on the compile commands of the active
  configuration; clangd starts again when they change, and after a crash.
  The lines an `#if` leaves out are dimmed. Alt+O switches between a
  header and its source.
- Visual Studio solutions (.sln, .vcxproj, property sheets, filters), CMake
  with presets, and Makefiles are read as projects; a folder of sources
  without one builds with the configured compiler, as before.
- A Solution Explorer beside the files, with the configuration picker, the
  startup project, and a project's properties.
- Build, Rebuild, Clean, Run and Debug (GDB or LLDB) of the startup project
  in the top bar; compiler errors go to Problems.
- `.h` files are C++, as clangd reads them; in a folder of C alone they are
  read as C. `.inc`, `.hpp`, `.inl` and the other C++ files are C++.
- The compilation database is no longer written into the project, nor is
  `.bmeditor-c.json` into a folder that has no loose sources.
- Needs BMEditor 0.1.10.

## 0.1.1

- `.h` files are identified and colored as C; `.inc` files remain separate
  pink C headers.

## 0.1.0

- C and header highlighting, clangd language-server support, and header-path
  completion for standard, compiler, and configured include folders.
- C project explorer and project-scoped compiler, include-folder, linker and
  build-output settings; build project sources with the configured compiler.
- GDB debugging through BMEditor's DAP integration.
