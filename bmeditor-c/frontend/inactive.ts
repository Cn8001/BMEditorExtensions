import { RangeSetBuilder, StateEffect, StateField, type Extension, type Text } from '@codemirror/state'
import { Decoration, EditorView, type DecorationSet } from '@codemirror/view'

// Inactive regions: the lines clangd says the preprocessor leaves out (an
// #if 0, the other platform's #ifdef), dimmed, as Visual Studio does.
// clangd sends them in textDocument/inactiveRegions, which the frontend
// hears through api.lsp.on.

export interface Region {
  start: { line: number }
  end: { line: number }
}

export const setInactive = StateEffect.define<Region[]>()

const dim = Decoration.line({ class: 'bmx-c-inactive' })

// decorations marks each line of the regions, within the document.
export function decorations(doc: Text, regions: Region[]): DecorationSet {
  const lines = new Set<number>()
  for (const r of regions) {
    const from = Math.max(0, r.start.line)
    const to = Math.min(doc.lines - 1, r.end.line)
    for (let l = from; l <= to; l++) lines.add(l)
  }
  const b = new RangeSetBuilder<Decoration>()
  for (const l of [...lines].sort((a, b) => a - b)) b.add(doc.line(l + 1).from, doc.line(l + 1).from, dim)
  return b.finish()
}

const field = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(value, tr) {
    let out = value.map(tr.changes)
    for (const e of tr.effects) if (e.is(setInactive)) out = decorations(tr.state.doc, e.value)
    return out
  },
  provide: (f) => EditorView.decorations.from(f),
})

// The theme is CodeMirror's, scoped by it to the editor.
const theme = EditorView.baseTheme({
  '.bmx-c-inactive': { opacity: '0.5' },
})

export const inactiveRegions: Extension = [field, theme]
