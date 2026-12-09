# PlantUML for BMEditor

[PlantUML](https://plantuml.com) diagrams in BMEditor: `.puml`, `.plantuml`,
`.pu`, `.iuml` and `.wsd` files are highlighted, and their diagrams are drawn
beside the text, following your typing.

**Show diagrams** in Settings (Ctrl+,) says where they show:

| Choice | Where | BMEditor |
|---|---|---|
| In the editor (default) | Beside the text, as the HTML and OpenAPI previews: **Source**, **Split** and **Preview** at the top right of the tab, or Ctrl+Shift+V | 0.1.12 and later |
| Bottom panel | A **PlantUML** tab in the bottom panel, there only while a PlantUML file is the active tab | any |
| Window | A window of its own you can move anywhere, out of the editor's too. It shows the last PlantUML file you had active and opens again when you switch to one, unless you closed it | 0.1.7 and later |
| Nowhere | Highlighting only | any |

A choice your BMEditor lacks is refused: it goes back to the one before, and
a notice says which BMEditor it needs. In an older BMEditor, In the editor
left as the default shows the bottom panel. With the bottom panel or the window,
a PlantUML tab has a view button at its top right, and Ctrl+Shift+V, to
show its diagrams there again; **PlantUML: Preview** in the command palette
does the same.

A file may hold several diagrams, `@startuml` to `@enduml` each (or
`@startmindmap`, `@startgantt` and the rest); they show one under another.
A file with no `@start` line is taken as one diagram. Click the drawing to
switch between fitting the width and actual size.

A diagram PlantUML cannot read shows as PlantUML draws its error, and the
error goes to Problems on its line.

## Drawing

The extension needs a PlantUML to draw with. **Draw with** in Settings
picks it, and shows only what that choice needs:

- **The plantuml command** (the default): the one on the PATH, such as
  `apt install plantuml` or `brew install plantuml` give.
- **plantuml.jar**: a jar from the [PlantUML downloads](https://plantuml.com/download),
  picked in **plantuml.jar**, run with Java (`JAVA_HOME`'s, else the `java`
  on the PATH).
- **PlantUML server**: `https://www.plantuml.com/plantuml` or one of your
  own, in **Server**. Your diagrams are sent to it; with the other two,
  nothing leaves your machine.

The command and the jar are started once, the first time a diagram is drawn, and kept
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
