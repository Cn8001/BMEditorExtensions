# Changelog

## 0.1.0

- PlantUML files (`.puml`, `.plantuml`, `.pu`, `.iuml`, `.wsd`) with
  highlighting and their diagrams drawn as you type.
- Show diagrams in Settings: in the editor, as the HTML and OpenAPI
  previews (Source, Split and Preview, Ctrl+Shift+V; BMEditor 0.1.12), in
  a PlantUML tab of the bottom panel while a PlantUML file is active, in a
  window of their own (BMEditor 0.1.7), or nowhere. Settings offers In the
  editor only in an editor that has it.
- A view button at the top right of a PlantUML tab, and Ctrl+Shift+V, show
  the diagrams in the panel or the window, where the editor has no Source,
  Split and Preview buttons for them.
- Draw with in Settings: the plantuml command, a plantuml.jar run with
  Java, or a PlantUML server, each with only the field it needs. The
  command and the jar are kept running, so a diagram draws in a fraction
  of a second.
- A diagram PlantUML cannot read shows as its error, and the error goes to
  Problems on its line.
