import { StateEffect, StateField, type EditorState, type Extension, type Range } from '@codemirror/state'
import { Decoration, EditorView, WidgetType, type DecorationSet } from '@codemirror/view'
import { hotLines, profiles } from './profile'

// After a profile, each line that cost something says what at its end. The
// notes go when the file is edited: the line numbers are then not its own.

export const refreshNotes = StateEffect.define<null>()

class Note extends WidgetType {
  constructor(
    readonly text: string,
    readonly share: number,
  ) {
    super()
  }
  eq(o: Note) {
    return o.text === this.text
  }
  toDOM() {
    const el = document.createElement('span')
    el.className = 'cm-py-note'
    el.textContent = this.text
    if (this.share >= 0.2) el.classList.add('cm-py-hot')
    return el
  }
}

function notes(state: EditorState, path: string): DecorationSet {
  const p = profiles.current
  if (!p) return Decoration.none
  const marks: Range<Decoration>[] = []
  for (const [line, { text, share }] of hotLines(p, path)) if (line >= 1 && line <= state.doc.lines) marks.push(Decoration.widget({ widget: new Note(text, share), side: 1 }).range(state.doc.line(line).to))
  return Decoration.set(marks, true)
}

export function hotNotes(path: string): Extension {
  return [
    StateField.define<DecorationSet>({
      create: (state) => notes(state, path),
      update: (deco, tr) => (tr.effects.some((e) => e.is(refreshNotes)) ? notes(tr.state, path) : tr.docChanged ? Decoration.none : deco),
      provide: (f) => EditorView.decorations.from(f),
    }),
    EditorView.baseTheme({
      '.cm-py-note': { marginLeft: '3ch', fontFamily: 'var(--font-ui)', fontSize: '11px', color: 'var(--text-faint)', pointerEvents: 'none' },
      '.cm-py-hot': { color: 'var(--warning)' },
    }),
  ]
}
