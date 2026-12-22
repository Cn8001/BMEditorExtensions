import type { DebugLaunch, Problem } from '../bmext/bmeditor'
import { api, basename, call, fail, startupTarget, store, take, type WorkspaceAnswer } from './api'
import { inMain } from './remote'

// Build, Rebuild, Clean, Configure and Run, by the backend: it answers at
// once and tells how the job goes with notifications (cmd/c-host/jobs.go).

export type Verb = 'build' | 'rebuild' | 'clean' | 'configure' | 'run'

export const problemKey = 'c:build'

// A header's warning comes once from each file that includes it: kept by
// place and text, Problems shows it once.
const problems = new Map<string, Problem>()

export function problemId(p: Problem): string {
  return `${p.file}:${p.line}:${p.col}:${p.severity}:${p.message}`
}

export function addProblem(p: Problem): boolean {
  const id = problemId(p)
  if (problems.has(id)) return false
  problems.set(id, p)
  return true
}

export function clearProblems() {
  problems.clear()
  api.ui.setProblems(problemKey, [])
}

// The problems without a file (a linker's) go to Output only: Problems
// lists places.
function publish() {
  api.ui.setProblems(
    problemKey,
    [...problems.values()].filter((p) => p.file),
  )
}

const ended: Record<Verb, { failed: string; passed?: string }> = {
  build: { failed: 'Build failed', passed: 'Build succeeded' },
  rebuild: { failed: 'Rebuild failed', passed: 'Rebuild succeeded' },
  clean: { failed: 'Clean failed' },
  configure: { failed: 'CMake configure failed', passed: 'CMake configured' },
  run: { failed: 'The program stopped with an error' },
}

// waiting are the callers waiting for the end of a job: Debug builds,
// then starts the debugger.
let waiting: ((ok: boolean) => void)[] = []

export function listenJobs() {
  api.on('c/started', (s: { what: Verb }) => {
    store.job = s.what
    clearProblems()
  })
  api.on('c/output', (l: { stream: 'info' | 'stdout' | 'stderr'; text: string }) => {
    api.ui.output(l.text, l.stream === 'stderr' ? 'stderr' : l.stream === 'stdout' ? 'stdout' : 'info')
  })
  api.on('c/problem', (p: Problem & { source?: string }) => {
    if (!addProblem(p)) return
    if (!p.file) api.ui.output(`${p.severity}: ${p.message}`, 'stderr')
    publish()
  })
  api.on('c/workspace', (a: WorkspaceAnswer) => take(a))
  api.on('c/exit', (e: { what: Verb; error: string }) => {
    const stopped = store.stopping
    store.job = ''
    store.stopping = false
    const ok = !e.error
    const done = waiting
    waiting = []
    for (const resolve of done) resolve(ok)
    if (stopped || done.length) {
      if (!ok && done.length && !stopped) api.ui.toast('error', ended[e.what].failed, problems.size ? 'See Problems and Output.' : 'See Output.')
      return
    }
    const note = ended[e.what] ?? { failed: 'Failed' }
    if (!ok) api.ui.toast('error', note.failed, problems.size ? 'See Problems and Output.' : e.error)
    else if (note.passed) api.ui.toast('info', note.passed)
  })
}

// start runs a verb in the backend: on the whole workspace, or a target.
export async function start(verb: Verb, target = ''): Promise<boolean> {
  if (inMain('start', verb, target)) return true
  if (store.job) return false
  api.ui.showOutput?.()
  try {
    await call(verb, { target })
    return true
  } catch (err) {
    fail(`Cannot ${verb}${target ? ' ' + target : ''}`, err)
    return false
  }
}

// finish is the next job's end, true when it succeeded; it is asked for
// before the job starts, which can end before its call answers.
function finish(): { done: Promise<boolean>; cancel: () => void } {
  let resolve!: (ok: boolean) => void
  const done = new Promise<boolean>((r) => (resolve = r))
  waiting.push(resolve)
  return { done, cancel: () => (waiting = waiting.filter((w) => w !== resolve)) }
}

export async function stop() {
  store.stopping = true
  await call('stop').catch(() => {})
}

// debug builds the startup project (or target), then starts the debugger
// on it with the backend's launch: Visual Studio's F5.
export async function debug(target = '') {
  if (inMain('debug', target)) return
  if (!api.debug) {
    api.ui.toast('error', 'Debugging a project needs BMEditor 0.1.10 or later.')
    return
  }
  if (store.job || store.debugging) return
  store.debugging = true
  try {
    const built = finish()
    if (!(await start('build', buildTarget(target)))) {
      built.cancel()
      return
    }
    if (!(await built.done)) return
    const launch = await call<DebugLaunch>('debugLaunch', { target, adapter: store.debugger })
    await api.debug.start(launch)
  } catch (err) {
    fail('Debug', err)
  } finally {
    store.debugging = false
  }
}

// buildTarget is what a run or debug builds: the target, but a folder of
// sources builds as a whole.
function buildTarget(target: string): string {
  if (store.workspace?.system === 'loose') return ''
  return target || store.workspace?.startup || ''
}

export function canRun(): boolean {
  return !!startupTarget()?.runnable
}

export function startupName(): string {
  const t = startupTarget()
  return t ? t.name : store.workspace ? basename(store.workspace.root) : ''
}
