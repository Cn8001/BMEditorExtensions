# PlantUML for BMEditor

[PlantUML](https://plantuml.com) diagrams in BMEditor: `.puml`, `.plantuml`,
`.pu`, `.iuml` and `.wsd` files are highlighted, and their diagrams are drawn
beside the text, following your typing.

In BMEditor 0.1.12 and later the diagrams open in the editor itself, as the
HTML and OpenAPI previews do: **Source**, **Split** and **Preview** at the
top right of the tab, or Ctrl+Shift+V. **PlantUML: Preview** in the command
palette opens Split. In an older BMEditor they show in a **PlantUML** panel
at the bottom, which is there only while a PlantUML file is the active tab.

A file may hold several diagrams, `@startuml` to `@enduml` each (or
`@startmindmap`, `@startgantt` and the rest); they show one under another.
A file with no `@start` line is taken as one diagram. Click the drawing to
switch between fitting the width and actual size.

A diagram PlantUML cannot read shows as PlantUML draws its error, and the
error goes to Problems on its line.

## Drawing

The extension needs a PlantUML to draw with. In Settings (Ctrl+,):

- **plantuml.jar**: the jar, from the
  [PlantUML downloads](https://plantuml.com/download), run with **Java**
  (java on the PATH when left empty). Left empty, the `plantuml` command on
  the PATH is used, such as `apt install plantuml` or `brew install plantuml`
  give.
- **PlantUML server**: draw with a server instead, such as
  `https://www.plantuml.com/plantuml` or one of your own. Your diagrams are
  sent to it; with it empty, nothing leaves your machine.

PlantUML is started once, the first time a diagram is drawn, and kept
running on a port of 127.0.0.1 only, so later drawings take a fraction of a
second. It runs in the open folder, so `!include` paths are read from
there. Most diagrams need nothing more; class, component and state diagrams
also need [Graphviz](https://graphviz.org) unless they say
`!pragma layout smetana`.

## Install

In BMEditor, open Extensions (Ctrl+Shift+X), enter

```
https://github.com/Cn8001/BMEditorExtensions/releases/download/plantuml/latest/plantuml.zip
```

and reload the window when asked.

To build it yourself, run `make dist` (Node and Go needed) and pick `dist` with
the folder button in Extensions.

## License

MIT. See [LICENSE](LICENSE).
