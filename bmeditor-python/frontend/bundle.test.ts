import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import * as cmAutocomplete from '@codemirror/autocomplete'
import * as cmLanguage from '@codemirror/language'
import { ensureSyntaxTree, foldable, getIndentation, language, LanguageSupport, StreamLanguage, syntaxTree } from '@codemirror/language'
import * as cmState from '@codemirror/state'
import { EditorState } from '@codemirror/state'
import * as cmView from '@codemirror/view'
import * as lezerHighlight from '@lezer/highlight'
import { describe, expect, it } from 'vitest'
import * as vue from 'vue'
import type { Contributions } from '../bmext/bmeditor'
import { fake, tab } from './test/fake'

// The built script, run as the editor runs it: CodeMirror and Vue are the
// editor's, while the Lezer grammar it bundles brings its own copy of
// @lezer/common, which must still work with them.
function load(): Contributions {
  const shared = { vue, cmState, cmView, cmLanguage, cmAutocomplete, lezerHighlight }
  ;(globalThis as any).bmeditor = { version: 1, shared }
  const code = readFileSync(resolve(__dirname, '../dist/frontend/index.js'), 'utf8')
  const f = fake('python', [tab('/w/test_a.py', 'python')])
  new Function(`${code}\nreturn bmext_python`)().default(f.api)
  return f.registered[0]
}

const doc = `import os

def test_twice(v):
    if v:
        return os.name  # note
    return None
`

describe('the built script', () => {
  const stream = new LanguageSupport(StreamLanguage.define({ name: 'python-stream', token: (s) => (s.next(), null), languageData: { autocomplete: ['def'] } }))
  const support = load().languages![0].support!(tab('/w/test_a.py', 'python'))
  const s = EditorState.create({ doc, extensions: [stream, support, cmLanguage.indentUnit.of('    ')] })
  ensureSyntaxTree(s, doc.length, 5000)

  it('parses, folds and indents Python with Lezer’s grammar', () => {
    expect(s.facet(language)?.name).toBe('python')
    expect(syntaxTree(s).type.name).toBe('Script')
    const line = s.doc.line(3)
    expect(foldable(s, line.from, line.to)).toBeTruthy()
    expect(getIndentation(s, s.doc.line(5).from)).toBe(8)
  })

  it('offers no words of its own: completion is basedpyright’s', () => {
    expect(s.languageDataAt<unknown>('autocomplete', doc.indexOf('return')).some(Array.isArray)).toBe(false)
    expect(s.languageDataAt<{ line: string }>('commentTokens', 5)[0]?.line).toBe('#')
  })
})
