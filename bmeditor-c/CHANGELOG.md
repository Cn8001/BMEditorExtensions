# Changelog

## 0.3.2

- Project Settings › C/C++ › Program arguments: what Run and Debug start
  the program with, in a Makefile or compile_commands.json project whose
  Program is set.

## 0.3.1

- Solution Explorer in a window of its own is now the first setting under
  Settings › C/C++, an On/Off switch with its explanation, where it was a
  small checkbox far down the page.

## 0.3.0

- Debugging very large programs with LLDB starts sooner and takes far less
  memory: debug symbols are read when they are needed rather than all at the
  start, and a breakpoint is looked for only in the module its file is built
  into. When the module is not known, the Debug Console says so before every
  module is searched. Write a function breakpoint as `Module!Function` to
  look only in that module.
- LLDB is found where LLVM's installer puts it, not only on PATH.
- The Solution Explorer can be a window of its own, to keep on another
  screen: turn on Solution Explorer in a window of its own in Settings ›
  C/C++. Everything it does beside the files works there too.
- The status bar says "Loading index…" while clangd reads the index it
  stored, where it said "indexing: 0/1" as if it were stuck. The counts show
  once there is something to index.
- When clangd stops, Output says with which exit code.
- New settings, under Settings › C/C++: what of clangd's work the status bar
  shows, when LLDB reads debug symbols, whether breakpoints keep to their
  module, what to do when the module is not known, and more modules to look
  in.

## 0.2.9

- The Solution Explorer makes, renames, deletes and moves files, as the
  editor's Explorer does: New File, New Folder, Rename (F2) and Delete
  (Del) on a right click, and a file or folder dragged onto another
  folder moves there. Tabs on a renamed or moved file follow it, and a
  deleted file's tab closes. BMEditor 0.2.0 asks for the name, and asks
  before a Delete, in its own box; an older one asks over the tree.
- In a Visual Studio project the .vcxproj and .vcxproj.filters change as
  Visual Studio changes them, and nothing else in them does: their line
  ends, indentation and order stay.
  - A new `.cpp` goes in as `ClCompile` and a header as `ClInclude`, in
    the filter it was made in, and on disk beside that filter's files.
  - New Filter makes a filter. A file dragged onto another filter changes
    filter and stays where it is on disk.
  - Deleting a filter takes it and its files out of the project, as
    Visual Studio's Remove does; the files stay on disk. Exclude From
    Project does that for one file.
  - Unreal Engine's filters are its folders: renaming or moving one does
    the same to the folder, and the project files follow.
- A CMake target lists its files in CMakeLists.txt, so a new file is made
  and opened, and the Solution Explorer says to add it there.
- A folder with no files yet shows in the Solution Explorer of a CMake,
  Makefile or plain folder project, so New Folder is seen at once.
- `#include "CoreMin` with the quote the editor closed became
  `CoreMinimal.h""` on a pick: the closing quote or bracket is no longer
  inserted when the line has it already.
- Nothing is offered after `#pragma`, `#error` or `#warning`: clangd has
  nothing for a pragma, and in a file it had not read yet `#pragma once`
  offered `std::once_flag`.
- In a macro's call the signature tooltip shows the macro's parameters.
  clangd has no signature help for a macro, and in `DRAW_Vector(` it
  showed `DrawDebugLine`'s, the call the macro's body makes with the
  argument. clangd's hover says what the name is.
- A long configuration name no longer pushes the Solution Explorer's
  buttons to the next line.

## 0.2.8

- A name clangd ranks high is no longer missing from the list. clangd
  picks a hundred names from its index by a rough rank before it ranks
  them: in an actor's `Tick`, `DrawDebug` listed `FRigUnit_DrawDebug...`
  structs but not `DrawDebugSphere`, and `Get` had no `GetWorld`. From the
  second letter on clangd is asked for 500 names, 1000 from the fourth,
  and the editor gets the best hundred, those starting with the word
  first. A `--limit-results` in the clangd arguments is left as it is.
- The list is asked for again as the word grows, as VS Code does with
  clangd. In the first seconds after a file opens clangd's index is not
  loaded yet, and the short list it gave then stayed.

## 0.2.7

- Nothing is offered inside a string or a character literal. Before clangd
  has read a file's includes it answers from the file's words, without the
  code around them, so `"f` offered function names. An `#include`'s name is
  still completed.
- A class comes before its constructors in the list: in an expression
  clangd offers `FString` and each of its constructors, and could rank a
  constructor first.
- Macros say macro in the list, and one without parameters
  (`PLATFORM_WINDOWS`) shows as a constant, not as a plain word.
- A name nearly typed out comes first. clangd put
  `UE_LOG_EXPAND_IS_FATAL_SetColor` above `UE_LOG` for `UE_LO`, and twelve
  `TEXTURE..._API` macros above `TEXT`; its score is now weighed by how
  much of a name is typed, from the second letter on. A variable of the
  function stays on top.

## 0.2.6

- GDB no longer hangs when a program stops before a `std::vector` (or any
  container) is constructed, where it grew until memory ran out: GDB read
  every element of each variable to count them, and the garbage length of
  an unconstructed vector is in the trillions. The elements are read when
  the editor opens a variable, as many as it asks for, or GDB's own
  `print elements` (200) when it names no range. A real vector of millions
  shows at once too. The debugger runs as `c-host gdb`, which starts
  `gdb -i dap` with this loaded from the extension's data folder; it uses
  the Python inside GDB, as `gdb -i dap` itself does.
- The debugger shows the variables again. The editor asks for them 100 at a
  time, and GDB failed any request for more than there were ("list index out
  of range"), so the Variables view stayed empty. The request is now cut at
  the last variable.
- Build, Run and Debug (F5, F10) of a Visual Studio solution's project that
  sits in a solution folder, such as Unreal's `Engine\UE5`, build that
  project again. MSBuild names such a project's target by its folders,
  `Engine\UE5`; the extension asked for `UE5`, which no project has, so the
  build failed and the debugger never started.

## 0.2.5

- clangd reads its compilers (for `--query-driver`) from a small
  `drivers.json` the backend writes beside the compilation database, where
  it read the whole database before starting. A database of any size, such
  as Unreal's, no longer holds clangd's start, and a cross compiler's
  project bigger than 32 MB gets its system headers too

## 0.2.4

- clangd starts at once on a Visual Studio solution with tens of thousands
  of files, such as Unreal's `UE5.sln`, where on Windows the editor gave up
  with "request timed out" before it had started: the compiler a database
  names without a folder (`clang-cl`) is looked up on PATH once, where it
  was looked up again for each of its commands.

## 0.2.3

- Run and Debug work again in a folder read from its `compile_commands.json`
  (Unreal's), where 0.2.2 left them disabled: the `program` setting names
  what they start, and the new `buildCommand` setting is what Build runs,
  and what Run and Debug build with first.

## 0.2.2

- A folder with a `compile_commands.json` at its root, such as one
  UnrealBuildTool's `-mode=GenerateClangDatabase` wrote, gives clangd that
  database as it is, where it was read as a plain folder of sources whose
  commands knew no include folders or defines. `Auto` picks it after a
  solution, CMake and a Makefile; the `system` setting names it `compdb`.

## 0.2.1

- `.h` files are C/C++ headers, and `.hpp`, `.hh`, `.hxx` and `.h++` are
  C++ headers: languages of their own, with icons of their own, where
  they were C++ files. clangd reads them as before.
- Completion puts the project's names before those of the system's and the
  compiler's headers (`<string.h>`, `<stdlib.h>`) among names that match
  what is typed as well.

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
- clangd installs itself: with none on the machine, LLVM's release is
  downloaded the first time a C or C++ file opens, its checksum checked,
  while the editor carries on.
- clangd answers the editor at once, also when the compilation database is
  still being written (a large solution, `make -n`), and then starts again
  on it: the editor no longer gives up with "request timed out".
- C++ files have a C++ icon of their own, pink, in the editor's Explorer and
  the Solution Explorer.
- A folder with any C++ in it (a C++ source, `CXXFLAGS` in its Makefile)
  opens as a C++ project; one of C alone stays a C project.
- A folder of sources no longer gives clangd the C compiler's include
  folders by hand: clangd asks the compiler, so `<string>` and `<cstdlib>`
  are found. Where no compiler is named, gcc comes before clang outside
  Windows, as clang picks a GCC folder without C++ headers on Ubuntu.
- The Solution Explorer opens by itself in a C or C++ project; a C# project
  keeps its own.
- The compilation database is no longer written into the project, nor is
  `.bmeditor-c.json` into a folder that has no loose sources.
- Unreal Engine games: their generated solution opens at once where it
  took seconds, and its compilation database is kilobytes where it was
  gigabytes, which clangd never got through. The engine's project is read only when it is opened in the
  Solution Explorer and left out of the database; long command lines
  share response files; `/Zc:preprocessor` reaches clang as Unreal needs
  it, so the engine's headers no longer fail every file.
- C and C++ are coloured by Lezer's C++ grammar, as Go is by its own:
  calls, declarations, types, macros (`UCLASS`), `const`, `this`.
- Completion is clangd's alone: keywords no longer pop up in comments,
  strings, or among a struct's members, and labels have no leading space.
- The first time a folder is opened, clangd no longer fails to start when
  its compilation database is written quickly.
- A method defined outside its class (`void AGameMode::Tick()`) and one
  declared in it are coloured as functions, before clangd has the file too.
- clangd's colours (classes, methods, fields, macros) come once it has
  parsed a file, also an Unreal file that takes it longer than the editor
  waits.
- In an `#include` line, names read `Actor.h`, not `Actor.h"`, and say
  whether they are a header or a folder.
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
