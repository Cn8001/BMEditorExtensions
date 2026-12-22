import { reactive } from 'vue'
import type { Problem } from '../bmext/bmeditor'
import { api, basename } from './api'

// The project's tests, as they are found and as they end.

export type Outcome = 'running' | 'passed' | 'failed' | 'skipped'

export interface Test {
  id: string // path::Class::name
  file: string
  line: number
  outcome?: Outcome
  seconds?: number
  message?: string
  text?: string
  at?: number // the line it failed at
}

export const tests = reactive({
  all: new Map<string, Test>(),
  broken: [] as { id: string; text: string }[],
  collected: false,
})

export const testProblems = 'python:tests'

const norm = (s: string) => s.replace(/\\/g, '/')

// covers says whether the test is what id names: itself, one of its
// parameters (name[1]), or a test in that class or file.
export function covers(id: string, test: string): boolean {
  id = norm(id)
  test = norm(test)
  return test === id || test.startsWith(id + '::') || test.startsWith(id + '[')
}

let whole = false

// begin marks the tests about to run; none named is all of them.
export function begin(ids: string[], collect: boolean) {
  whole = collect || !ids.length
  if (whole) tests.broken = []
  if (collect) return
  for (const t of tests.all.values()) if (!ids.length || ids.some((id) => covers(id, t.id))) tests.all.set(t.id, { id: t.id, file: t.file, line: t.line, outcome: 'running' })
  publish()
}

export interface TestEvent {
  event: 'tests' | 'start' | 'result' | 'broken'
  id?: string
  tests?: Test[]
  outcome?: Outcome
  seconds?: number
  message?: string
  text?: string
  line?: number
}

export function hear(e: TestEvent) {
  const id = e.id ?? ''
  if (e.event === 'tests') {
    const old = new Map(tests.all)
    if (whole) tests.all.clear()
    for (const t of e.tests ?? []) tests.all.set(t.id, { ...old.get(t.id), ...t })
    tests.collected = true
  } else if (e.event === 'broken') tests.broken.push({ id, text: e.text ?? '' })
  else {
    const t = tests.all.get(id) ?? { id, file: id.split('::')[0], line: 1 }
    if (e.event === 'start') tests.all.set(id, { id, file: t.file, line: t.line, outcome: 'running' })
    // A test fails once and may pass its teardown: the failure stays.
    else if (t.outcome !== 'failed') tests.all.set(id, { ...t, outcome: e.outcome, seconds: e.seconds, message: e.message, text: e.text, at: e.line })
  }
}

// ended clears what never came to an end, and tells Problems.
export function ended() {
  for (const t of tests.all.values()) if (t.outcome === 'running') tests.all.set(t.id, { ...t, outcome: undefined })
  publish()
}

function publish() {
  const problems: Problem[] = []
  for (const t of tests.all.values()) if (t.outcome === 'failed') problems.push({ file: t.file, line: t.at || t.line, col: 1, severity: 'error', message: `${nameOf(t.id)}: ${(t.message || 'failed').split('\n')[0]}`, source: 'test' })
  api.ui.setProblems(testProblems, problems)
}

export function resetTests() {
  tests.all.clear()
  tests.broken = []
  tests.collected = false
  api.ui.setProblems(testProblems, [])
}

export const nameOf = (id: string) => id.split('::').slice(1).join('.')

export function outcomeOf(list: Test[]): Outcome | undefined {
  const all = list.map((t) => t.outcome)
  if (all.includes('running')) return 'running'
  if (all.includes('failed')) return 'failed'
  if (all.includes('passed')) return all.every((o) => o) ? 'passed' : undefined
  return all.length && all.every((o) => o === 'skipped') ? 'skipped' : undefined
}

export interface Group {
  file: string
  name: string
  tests: Test[]
}

export function groups(): Group[] {
  const by = new Map<string, Test[]>()
  for (const t of tests.all.values()) by.set(t.file, [...(by.get(t.file) ?? []), t])
  return [...by].sort(([a], [b]) => a.localeCompare(b)).map(([file, list]) => ({ file, name: basename(file), tests: list.sort((a, b) => a.line - b.line) }))
}
