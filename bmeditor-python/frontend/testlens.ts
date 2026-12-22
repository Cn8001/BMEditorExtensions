import { StateEffect, StateField, type EditorState, type Extension, type Range } from '@codemirror/state'
import { Decoration, EditorView, WidgetType, type DecorationSet } from '@codemirror/view'
import { debugTests, runTests } from './jobs'
import { covers, outcomeOf, tests, type Outcome } from './tests'

// Run and debug links over each test and test class, with its last result:
// the editor's own for Go (editor/testlens.ts), for Python.

export const refreshLens = StateEffect.define<null>()

export const isTestFile = (path: string) => /(^|[\\/])(test_[^\\/]*|[^\\/]*_test|tests?)\.py$/.test(path)

export interface Found {
  id: string
  line: number
  indent: string
  kind: 'class' | 'test'
}

// testsIn finds the tests by their text: test functions, and those in
// classes named Test... or that are a TestCase.
export function testsIn(lines: Iterable<string>, path: string): Found[] {
  const out: Found[] = []
  let cls: Found | null = null
  let used = false
  let decorated = 0
  let n = 0
  let quote = ''
  for (const text of lines) {
    n++
    // Code in a docstring is no test.
    let inside = !!quote
    for (const m of text.matchAll(/"""|'''/g)) quote = quote ? (quote === m[0] ? '' : quote) : m[0]
    if (inside) continue
    if (/^\s*@/.test(text)) {
      decorated ||= n
      continue
    }
    const c = /^class\s+(\w+)\s*(\([^)]*\))?/.exec(text)
    const t = /^(\s*)(?:async\s+)?def\s+(test\w*)\s*\(/.exec(text)
    if (c) {
      cls = /^Test/.test(c[1]) || /TestCase\b/.test(c[2] ?? '') ? { id: `${path}::${c[1]}`, line: decorated || n, indent: '', kind: 'class' } : null
      used = false
    } else if (/^\S/.test(text) && !/^[#)\]}]/.test(text) && !t) cls = null
    if (t && !t[1]) cls = null
    if (t && (!t[1] || cls)) {
      if (cls && !used) out.push(cls)
      used = true
      out.push({ id: `${cls ? cls.id : path}::${t[2]}`, line: decorated || n, indent: t[1], kind: 'test' })
    }
    if (text.trim()) decorated = 0
  }
  return out
}

const icons: Record<Outcome, string> = { running: 'loading codicon-modifier-spin', passed: 'pass-filled', failed: 'error', skipped: 'circle-slash' }

class Lens extends WidgetType {
  constructor(
    readonly id: string,
    readonly label: string,
    readonly indent: string,
    readonly state: Outcome | undefined,
  ) {
    super()
  }
  eq(o: Lens) {
    return o.id === this.id && o.label === this.label && o.indent === this.indent && o.state === this.state
  }
  toDOM() {
    const dom = document.createElement('div')
    dom.className = 'cm-py-lens'
    if (this.indent) dom.style.paddingLeft = `calc(${this.indent.replace(/\t/g, '    ').length}ch + 6px)`
    if (this.state) dom.appendChild(document.createElement('i')).className = `codicon codicon-${icons[this.state]} cm-py-${this.state}`
    const link = (text: string, act: () => void) => {
      const el = dom.appendChild(document.createElement('span'))
      el.className = 'cm-py-link'
      el.textContent = text
      el.addEventListener('mousedown', (e) => {
        e.preventDefault()
        act()
      })
    }
    link(`▶ ${this.label}`, () => void runTests([this.id]))
    dom.append('·')
    link('debug', () => void debugTests([this.id]))
    return dom
  }
  ignoreEvent() {
    return false
  }
}

function lenses(state: EditorState, path: string, on: boolean): DecorationSet {
  if (!on) return Decoration.none
  const found = testsIn(state.doc.iterLines(), path)
  if (!found.length) return Decoration.none
  const known = [...tests.all.values()]
  const outcome = (id: string) => outcomeOf(known.filter((t) => covers(id, t.id)))
  const marks: Range<Decoration>[] = []
  const put = (line: number, id: string, label: string, indent: string) => marks.push(Decoration.widget({ widget: new Lens(id, label, indent, outcome(id)), block: true, side: -1 }).range(state.doc.line(line).from))
  const count = found.filter((f) => f.kind === 'test').length
  put(1, path, count === 1 ? 'run the test in this file' : `run all ${count} tests in this file`, '')
  for (const f of found) put(f.line, f.id, f.kind === 'class' ? 'run class' : 'run test', f.indent)
  return Decoration.set(marks, true)
}

export function testLens(path: string, on: () => boolean): Extension {
  if (!isTestFile(path)) return []
  return [
    StateField.define<DecorationSet>({
      create: (state) => lenses(state, path, on()),
      update: (deco, tr) => (tr.docChanged || tr.effects.some((e) => e.is(refreshLens)) ? lenses(tr.state, path, on()) : deco),
      provide: (f) => EditorView.decorations.from(f),
    }),
    EditorView.baseTheme({
      '.cm-py-lens': { display: 'flex', alignItems: 'center', gap: '6px', paddingLeft: '6px', fontFamily: 'var(--font-ui)', fontSize: '11.5px', lineHeight: '1.6', color: 'var(--text-faint)' },
      '.cm-py-link': { cursor: 'pointer' },
      '.cm-py-link:hover': { color: 'var(--accent)', textDecoration: 'underline' },
      '.cm-py-lens .codicon': { fontSize: '12px' },
      '.cm-py-passed': { color: 'var(--success)' },
      '.cm-py-failed': { color: 'var(--error)' },
    }),
  ]
}
