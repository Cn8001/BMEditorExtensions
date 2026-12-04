import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import * as vue from 'vue'
import * as cmState from '@codemirror/state'
import * as cmView from '@codemirror/view'
import * as cmLanguage from '@codemirror/language'
import * as cmAutocomplete from '@codemirror/autocomplete'
import * as lezerHighlight from '@lezer/highlight'
import { EditorState, type Extension } from '@codemirror/state'
import { HighlightStyle, LanguageSupport, StreamLanguage, ensureSyntaxTree, foldable, getIndentation, highlightingFor, language, syntaxHighlighting, syntaxTree } from '@codemirror/language'
import { tags as t } from '@lezer/highlight'
import type { Contributions } from '../bmext/bmeditor'
import { fake, tab } from './test/fake'

// The built script, run as the editor runs it: CodeMirror and Vue from
// window.bmeditor.shared, while the C++ grammar it bundles (Lezer's) has
// its own copy of @lezer/common. That copy must not break the editor's
// language, highlighting, folding and indentation.

function load(): Contributions {
  const shared = { vue, cmState, cmView, cmLanguage, cmAutocomplete, lezerHighlight }
  ;(globalThis as any).bmeditor = { version: 1, shared }
  const code = readFileSync(resolve(__dirname, '../dist/frontend/index.js'), 'utf8')
  const ext = new Function(`${code}\nreturn bmext_c`)()
  const f = fake('cpp', [tab('/w/a.cpp', 'cpp')])
  f.answers.workspace = () => ({ workspace: null, changed: false, clangd: '/usr/bin/clangd', debugger: '' })
  ext.default(f.api)
  return f.registered[0]
}

// The editor's own: its colours (a few of them) and the stream grammar the
// manifest names, with the keywords it offers.
const editorStyle = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.definitionKeyword], class: 'kw' },
  { tag: [t.function(t.definition(t.variableName)), t.function(t.variableName), t.function(t.propertyName)], class: 'fn' },
  { tag: [t.typeName, t.standard(t.typeName)], class: 'ty' },
  { tag: t.lineComment, class: 'cm' },
])
const streamGrammar = new LanguageSupport(
  StreamLanguage.define({
    name: 'clike',
    token: (s) => (s.next(), null),
    languageData: { autocomplete: ['inline', 'int'] },
  }),
)

const doc = `#define LIMIT 10
// in a comment
static const int limit = LIMIT;
struct Point { int x; };
UCLASS()
class GAME_API AThing : public AActor { GENERATED_BODY() public: void OnTick(float D) override; ~AThing(); };
void AThing::OnTick(float D) {}
AThing::~AThing() {}
int twice(int v) {
  if (v > limit) {
    return v;
  }
  return this_is(v) * 2;
}
`

function state(extensions: Extension): EditorState {
  const s = EditorState.create({ doc, extensions })
  ensureSyntaxTree(s, doc.length, 5000)
  return s
}

describe('the built script', () => {
  const c = load()
  const support = c.languages!.find((l) => l.id === 'cpp')!.support!(tab('/w/a.cpp', 'cpp'))
  const s = state([streamGrammar, support, syntaxHighlighting(editorStyle)])

  it('parses C++ with Lezer’s grammar, over the stream grammar the manifest names', () => {
    expect(s.facet(language)?.name).toBe('cpp')
    expect(syntaxTree(s).type.name).toBe('Program')
  })

  it('colours calls, definitions, types and what the editor’s style leaves plain', () => {
    const tagsAt = (marker: string, offset = 0) => {
      const pos = doc.indexOf(marker) + offset
      const node = syntaxTree(s).resolveInner(pos + 1, 1)
      const rule = lezerHighlight.getStyleTags(node)
      return rule ? highlightingFor(s, rule.tags) : null
    }
    expect(tagsAt('twice')).toContain('fn')
    expect(tagsAt('this_is')).toContain('fn')
    expect(tagsAt('Point')).toContain('ty')
    expect(tagsAt('int twice')).toContain('ty')
    expect(tagsAt('return')).toContain('kw')
    // const and a macro's name (Unreal's UCLASS) take the extension's
    // colours; the editor's style has none for them.
    expect(tagsAt('const')).toBeTruthy()
    expect(tagsAt('UCLASS')).toBeTruthy()
    expect(tagsAt('GENERATED_BODY')).toBeTruthy()
    expect(tagsAt('AActor')).toContain('ty')
    // A method: declared in its class, and defined outside it.
    expect(tagsAt('OnTick')).toContain('fn')
    expect(tagsAt('::OnTick', 2)).toContain('fn')
    expect(tagsAt('::~AThing', 2)).toContain('fn')
  })

  it('folds and indents by the syntax', () => {
    const line = s.doc.lineAt(doc.indexOf('int twice'))
    expect(foldable(s, line.from, line.to)).toEqual({ from: line.to, to: doc.lastIndexOf('}') })
    expect(getIndentation(s, doc.indexOf('return v;'))).toBe(4)
  })

  it('offers no keywords of its own: completion is clangd’s alone', () => {
    const sources = s.languageDataAt<unknown>('autocomplete', doc.indexOf('in a comment'))
    expect(sources.some((x) => Array.isArray(x))).toBe(false)
  })

  it('keeps the comment tokens for toggling comments', () => {
    expect(s.languageDataAt<{ line: string }>('commentTokens', doc.indexOf('twice'))[0]?.line).toBe('//')
  })
})
