# Changelog

Each version of bmext, newest first: the extension format, the package
manager, the SDKs and bmx. The version is in VERSION; its section here
becomes the notes of its release (scripts/release-bmext.sh), and a version
is released only when it has one.

## Unreleased

Released with BMEditor 0.2.0, as one version.

- `ui.prompt` and `ui.ask`: the box the editor's Explorer asks a name in,
  and its question with buttons, for an extension's own New, Rename and
  Delete. `session.renamed` moves the tabs on what moved on disk, and
  `session.close` closes a tab; the editor had both, now they are typed.
  Need BMEditor 0.2.0; an older editor has no `ui.prompt` or `ui.ask`.

## 0.3.2

- `entry` on a debugger: the function F10 and F11 stop on when they start
  a program, `main` when left out. `stdinArg`: the launch argument naming
  a file the program reads its standard input from, so the Debug Console
  can type into a program being debugged. Both need BMEditor 0.1.12; an
  older editor ignores them.

## 0.3.1

- `previews` in `register`: render a tab beside or instead of its text, as
  the editor's own Markdown, HTML and OpenAPI previews do, with the Source,
  Split and Preview buttons and Ctrl+Shift+V. `ui.previewTab(id, view)`
  switches a tab's view. Needs BMEditor 0.1.12; an older editor has no
  `ui.previewTab`, which is how a script tells.

## 0.3.0

- `detectIf` on a project kind: rules that look inside a top-level file,
  `{ "glob": "*.sln", "contains": "<GUID>" }`. BMEditor 0.1.10 tries them for
  every kind before any kind's `detect`, so a C++ solution and a C# one go
  to the right extension. An older editor ignores them.
- `api.debug.start` starts a debug session from launch arguments the
  extension computes, after it has built the program; `api.debug.status`
  follows it. Needs BMEditor 0.1.10.
- `api.lsp.request` and `api.lsp.on` reach the language server of a
  language: requests of the server's own and notifications the editor does
  not use. Needs BMEditor 0.1.10.
- `formatOnSave` in `register`: format a tab through its language server
  before it is saved. From BMEditor 0.1.10, Shift+Alt+F formats any language
  whose server formats, and languages of one extension that name the same
  server share one process.

## 0.2.9

- `popups`: an extension's view in a window of its own, opened with
  `ui.openPopup(id)` and closed with `ui.closePopup(id)`, which the user
  moves anywhere, out of the editor's window too. The window runs only that
  extension (`ui.inPopup`); what the view does to tabs, notices and
  Settings happens in the main window. Needs BMEditor 0.1.7: on an older
  one `ui.openPopup` is missing.

- A setting's `style` says how Settings shows it: `"switch"` shows a
  boolean as an On/Off button with a dot, green when on, with its
  description, for a setting that turns a whole part of the extension on
  or off. It is a hint: an editor that does not know it, 0.1.6 and older,
  shows a checkbox, so an extension needs no newer editor for it.

## 0.2.8

- `project` is the top bar's Run and Debug group for a project the
  extension serves, by kind or by its own `when`: its buttons, its menu,
  Stop and its logo, in place of Go's. Debug left out keeps the editor's
  debugger; `false` hides it. While it matches, the extension's `toolbar`
  is hidden, so that can stay for older editors. Needs BMEditor 0.1.6.

## 0.2.7

- `bmx check` notes an extension's older copy of the SDK's frontend types
  rather than failing: an extension updates them (bmx init) when it needs
  something new, so a change to them touches bmext alone. Its copy of the
  backend's host package, code the editor talks to, must still be this
  one.
- `binaryEditor` shows a file that is not text, an image aside, which
  the editor shows itself: its component gets the tab, and its `save`
  runs on Ctrl+S. A tab's `binary` says it is such a file. Needs BMEditor
  0.1.5.
- `sidebar` adds views to the sidebar, each with a button in its switch;
  one with `replaces: 'explorer'` is another view of the Explorer while
  its `when` holds, beside the files, as the C# extension's solution is.
  Needs BMEditor 0.1.5.

## 0.2.6

- A menu row can carry a button at its end (`MenuItem.action`), such as
  delete, chosen by its own id.
- `explorerHide` leaves a file or folder out of the Explorer: one the
  project's tools generate, which nobody edits.
- `bmx check` keeps every system's programs when it installs, so it finds
  them all again (`Manager.AllSystems`).

Both SDK additions need BMEditor 0.1.5.

## 0.2.5

- Update installs only something newer: a zip asked for with its ETag
  that is unchanged, or holds the version installed, and a git ref at the
  commit installed, return `pkgmgr.ErrUpToDate` and leave the extension
  as it is.
- An install keeps only this system's programs (`bin/x-<os>-<arch>`), and
  from a URL downloads `<name>-<os>-<arch>.zip` beside `<name>.zip` when
  there is one. `bmx pack` writes one for each system as well, and the
  release scripts publish them.
- `bmext.DataDir`, `ExtensionsDir` and `ExtensionData`: the one local
  folder the editor keeps everything but settings in. The editor names it
  to every program it starts as `BMEDITOR_DATA`; an extension keeps its
  downloads in `$BMEDITOR_DATA/extension-data/<name>`. `bmx dev` installs
  there.
- Clone folders a terminal left behind are removed after a day.

## 0.2.4

- A setting's `options` are its only values, shown as a dropdown, and
  `when` shows it only while other settings have the values it names:
  `"when": {"provider": "ollama"}`. BMEditor 0.1.5 shows both.
- `api.saveSettings(values)` changes some of the extension's global
  settings and keeps the rest, for choosing one outside Settings.
- `api.components.DropMenu`, the top bar's menu, for a toolbar button
  that opens one.

## 0.2.3

- Remove moves the extension's folder aside before deleting it. A folder
  a running program holds (on Windows, one another BMEditor window runs
  from) is left whole, with an error that says so, instead of half
  deleted and broken. Replace says the same.
- Install and Remove clear what earlier ones left behind: folders moved
  aside and stages of installs that stopped half way.

## 0.2.2

- `editor?: (tab) => Extension` in `register`: CodeMirror support for
  every tab, whatever its language, such as inline completion. BMEditor
  0.1.5 applies it.

## 0.2.1

- `api.ui.output(text, stream?)` and `api.ui.showOutput()` write to and
  open the extension's channel in Output, where BMEditor 0.1.5 also puts
  its backend's stderr and the stderr of its language servers.
- `pkgmgr.Manager.Release` is called before an installed extension is
  replaced or removed, so the editor can stop its programs first: on
  Windows a running backend or language server kept Update and a new
  install from replacing the folder. Replacing also retries briefly.
- Installing an extension's source folder, one whose manifest has a build
  step, installs what the build wrote (`dist/`) rather than the source,
  which lacks the programs and the script. If it is not built yet, the
  install says to build it first.

## 0.2.0

- `bmx dev -target os/arch` builds for another system, with `-dir` to
  install there: BMEditor on Windows from WSL, say.
- `api.session.openFile(path, pos?)` is in `bmeditor.d.ts`: it opens a file
  in a tab, or switches to it, and goes to a position.

## 0.1.0

- The extension format (`bmext.json`), the package manager that installs
  extensions from a folder, a zip or a git repository, the backend SDK
  (`host`) and the frontend kit (`frontend/`).
- **bmx**, the tool for writing an extension: `bmx init` makes one that
  builds on its own, with a copy of the SDK; `bmx dev` builds it for your
  system and installs it in BMEditor; `bmx check` installs it from a clean
  clone of its files, as BMEditor does from git; `bmx pack` makes the zip
  to publish.
