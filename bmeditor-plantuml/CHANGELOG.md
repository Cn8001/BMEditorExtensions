# Changelog

Each version of the PlantUML extension, newest first. The section of a
version becomes the notes of its release, and a version is published only
when it has a section here.

## 0.1.0

- PlantUML files (`.puml`, `.plantuml`, `.pu`, `.iuml`, `.wsd`) are
  highlighted, and their diagrams are drawn as you type. A file's
  `@startuml` blocks show one under another; a click switches between
  fitting the width and actual size. Needs BMEditor 0.1.5.
- Show diagrams in Settings says where they show. From BMEditor 0.1.12, in
  the editor beside the text, as the HTML and OpenAPI previews: Source,
  Split and Preview, and Ctrl+Shift+V. In any BMEditor, in a PlantUML tab
  of the bottom panel, there only while a PlantUML file is active; or in a
  window of their own you can move anywhere (BMEditor 0.1.7). Or nowhere.
  Settings offers only the places your BMEditor has.
- With the panel or the window, a PlantUML tab has a view button at its
  top right, and Ctrl+Shift+V, to show its diagrams there.
- Draw with in Settings picks what draws: the plantuml command on the
  PATH, a plantuml.jar run with Java, or a PlantUML server, each with only
  the field it needs. With the command or the jar nothing leaves your
  machine, and PlantUML stays running on 127.0.0.1, so a diagram draws in
  a fraction of a second.
- A diagram PlantUML cannot read shows as PlantUML draws its error, and the
  error goes to Problems on its line.
