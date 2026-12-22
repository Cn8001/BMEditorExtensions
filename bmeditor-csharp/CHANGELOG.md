# Changelog

Each version of the C# extension, newest first. The section of a version
becomes the notes of its release, and a version is published only when it
has a section here.

## 0.2.0

- The Solution Explorer can be a window of its own, to keep on another
  screen: turn on Solution Explorer in a window of its own, the first
  setting on the extension's page in Settings. Everything it does beside the files works
  there too, with Properties and the Inspector under it. It opens with the
  project, and Ctrl+Alt+L brings it back. The Assemblies view stays beside
  the files.
- Showing Unity's generated files in the Explorer takes effect when
  Settings closes, not at the next start.

## 0.1.9

- The Solution Explorer makes, renames, deletes and moves files, as the
  editor's Explorer does.
  - New File makes an empty file of any name next to New Script, and
    opens it.
  - F2 renames the selected row and Delete deletes it.
  - A file or folder dragged onto another folder moves there. In a Unity
    project its .meta goes with it, so its GUID and every reference to it
    stay.
  - Tabs on a renamed or moved file follow it, and the tabs of a deleted
    file, or of anything in a deleted folder, close.
- BMEditor 0.2.0 asks for a name, and asks before a Delete, in its own
  box, as its Explorer does. An older one asks over the tree, as before.
- The setting that writes a new script's .meta now does it for New File
  and New Folder too, and says so.
- Delete mentions the .meta only in a Unity project.
- Files linked from outside a project's folder, under Linked, cannot be
  made, renamed or moved there: Linked is no folder on disk.

## 0.1.8

- A Visual Studio solution of C++ projects alone is left to the C/C++
  extension: C# no longer shows its Solution Explorer and toolbar for it.
  A solution with no project yet still opens as C#.
- From BMEditor 0.1.10, a .sln with C# projects opens as C# even when
  another extension also claims .sln files.
- The C# server's colours (classes, methods, fields, constants, events)
  come once it has loaded the solution; before, C# kept the grammar's
  colours until it was edited.
- Snippets and Unity messages are no longer offered in comments and
  strings, and a `/*` comment no longer stops the highlighting.
- A folder with one .csproj and no solution opens in csharp-ls.
- The assembly graph's legend is one line below the graph, in short words
  where space is tight, instead of over the names of its lowest
  assemblies. A path too long for its line loses its start, not its file
  name.
- A long assembly name in the graph drops its leading parts
  (`…Gameplay.Runtime`); the pointer over it shows the whole name.

## 0.1.7

- C#: Run, C#: Build, C#: Test and C#: Stop in the command palette run
  dotnet on a .NET solution in BMEditor 0.1.5 too, whose top bar has no
  group for extensions.
- Needs BMEditor 0.1.5.

## 0.1.6

- From BMEditor 0.1.6, a folder with a .NET solution or project has Run,
  Build, Test and Stop in the top bar's Run and Debug group, with the C#
  logo in place of Go's: dotnet run, build and test on the chosen
  solution, its output in Output and its compiler messages in Problems.
  Run starts the solution's first program. Ctrl+F5 runs, Ctrl+Shift+B
  builds. A Unity project or package keeps the editor's group.

## 0.1.5

- In a C# project (Unity, a UPM package, a folder with a solution) the
  Explorer has a Files | Solution | Assemblies switch, as Rider has. Files
  is the folder, without what Unity writes for itself: Library, Temp,
  Logs, obj, UserSettings at the root, and the .csproj, .sln and .meta
  files. Solution is the Solution Explorer, Assemblies the assembly graph,
  each with the Inspector under it as Properties when an assembly
  definition or a package's package.json is open. The bottom panel keeps
  Unity. An editor before 0.1.5 keeps the panels as they were.
- The Solution Explorer opens on the solution with the open file
  selected, has one row of tools, joins a chain of folders that each hold
  only the next into one row (Assets/Scripts/Gameplay), shows a project's
  framework on hover only, and groups references into Projects, Packages
  and Assemblies, each closed, so a hundred of them stay out of the way.
- Properties follow the Solution Explorer's selection, as Visual Studio's
  do: a project shows its assembly, framework, output, project file, files
  and references, and in a Unity project its assembly definition, which
  Edit opens in the Inspector. The project's right-click menu opens its
  project file.
- A .sln is highlighted: its projects, sections, GUIDs and settings.
- A large solution opens at once in the Solution Explorer: a project's
  files are laid out when it is first opened, the filter looks only into
  the projects that have a match, after a pause in typing, and the
  solution's data stays out of Vue's reactivity. On 150 projects of 600
  files, opening went from 850 ms to 17 ms, and a filter most files match,
  such as "cs", from 590 ms to 3 ms. The rows come a page at a time as the
  list scrolls, with no limit, and only those on screen are drawn.
- The assembly graph stays readable with many assemblies: a layer wider
  than the panel wraps onto more rows, and Fit zooms out no further than
  readable, starting at the graph's top.

## 0.1.4

- The Solution Explorer shows the project's own projects, as Visual Studio
  does for Unity: those of registry, git and built-in packages are hidden,
  and the package button shows them in a Packages folder.
- A right click on a row: New Script, New Folder, Rename, Delete, Copy Path,
  Open Project File. Renaming or deleting an asset takes its .meta along,
  so its GUID stays.
- Track Active Item selects the open file in the tree; Collapse All.
- In a Unity project the Explorer leaves out the .csproj, .sln and .meta
  files Unity writes. Settings › C# › Show Unity's generated files, or the
  solution's right-click menu, brings them back. Needs BMEditor 0.1.5.

## 0.1.3

- Unity packages, generated projects and Roslyn's logs go in BMEditor's
  data folder (`extension-data/csharp`) rather than the user's cache and
  temp folders; logs older than three days are removed.

## 0.1.2

- C# is coloured as Visual Studio colours it: namespaces, types, methods
  and members, attributes and constants, besides keywords and strings.
  Raw (`"""`), verbatim and interpolated strings and `#region` lines too.

## 0.1.1

- Named bmeditor-csharp in Extensions.

## 0.1.0

- C# with a language server: `csharp-ls`, Roslyn's or OmniSharp's, on the
  folder's solution.
- Solution Explorer: solution folders, projects, references and files,
  with New Script for MonoBehaviours, ScriptableObjects, editors, tests and more.
- Assembly graph of the `.asmdef` files, with loops and missing references marked.
- Inspector for `.asmdef`, `.asmref` and a UPM package's `package.json`.
- Unity's compile errors in Problems, from its `Editor.log`.
- .meta tools: missing, left over and doubled `.meta` files, and assets
  renamed outside Unity, with fixes. Find an asset by GUID, copy a file's GUID.
- Completion of Unity's messages (`Awake`, `OnTriggerEnter`, ...), and
  Visual Studio's snippets (`prop`, `ctor`, `foreach`...) with Unity's own
  (`dlog`, `sfield`, `coroutine`...), taken with Tab.
- Without a solution, a UPM package or a Unity project gets the projects
  Unity would write, one per `.asmdef`, for the language server and the
  Solution Explorer. What they reference and the folder has not, the Test
  Framework and NUnit above all, comes from the packages Unity Hub's
  editor ships, under Packages in the Solution Explorer.
- What the language server says, a solution that did not load above all,
  is in Output.
- A folder with a `.sln`, `.slnx` or `.csproj` opens as a C# project; New
  Project › C# makes a console app. Project Settings › C# › Solution picks
  the solution to open; C#: Show This Solution shows the one in the tab.
- New Project › Unity Package.
