import { python } from '@codemirror/lang-python'
import { LanguageSupport } from '@codemirror/language'
import { Prec, type Extension } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import type { Tab } from '../bmext/bmeditor'
import { api, isPython } from './api'
import { hotNotes, refreshNotes } from './hotlines'
import { refreshLens, testLens } from './testlens'

// Lezer's grammar over the editor's stream one: it folds and indents by the
// syntax. Its own completion is left out, as basedpyright's is the list.
let grammar: Extension | null = null

function support(tab: Tab): Extension {
  grammar ??= Prec.high(new LanguageSupport(python().language))
  return [grammar, testLens(tab.path, () => lens), hotNotes(tab.path), EditorView.contentAttributes.of({ 'data-python': '' })]
}

let lens = true

export function setLens(on: boolean) {
  if (lens === on) return
  lens = on
  refreshAll()
}

export const languages = [{ id: 'python', support }]

// refreshAll draws the test links and the profile's notes again.
let queued = false

export function refreshAll() {
  if (queued) return
  queued = true
  setTimeout(() => {
    queued = false
    for (const tab of api.ide.tabs) if (isPython(tab)) api.session.dispatchTo(tab.id, { effects: [refreshLens.of(null), refreshNotes.of(null)] })
  }, 50)
}
