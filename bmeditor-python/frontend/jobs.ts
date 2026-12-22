import type { DebugLaunch } from '../bmext/bmeditor'
import { api, basename, call, fail, isPython, jobOutput, load, output, restartServer, show, store } from './api'
import { profiles, type Profile } from './profile'
import { begin, ended, hear, type TestEvent } from './tests'
import { refreshAll } from './languages'

// What the backend runs: a program (run, tests, profile), and a job on the
// environment (an install). It answers at once and tells how it goes.

let waiting: ((ok: boolean) => void)[] = []
let debugged = false // tests run in the debugger: they end with its session

export function listen() {
  api.on('py/started', (s: { what: string; title: string; command: string }) => {
    store.running = s.what
    store.title = s.title
    output.clear()
    output.add('info', `> ${s.command}\n`)
  })
  api.on('py/output', (o: { stream: string; text: string }) => output.add(o.stream, o.text))
  api.on('py/test', (e: TestEvent) => {
    hear(e)
    if (e.event !== 'start') refreshAll()
  })
  api.on('py/profile', (p: Profile) => {
    profiles.current = p
    refreshAll()
    show('profile')
  })
  api.on('py/exit', (e: { what: string; code: number; error: string }) => {
    store.running = ''
    output.add(e.code ? 'stderr' : 'info', `\n${e.error || `Finished with exit code ${e.code}`}\n`)
    if (e.what === 'tests' || e.what === 'collect') {
      ended()
      refreshAll()
    }
  })
  api.on('py/job', (j: { name: string }) => {
    store.job = j.name
    store.jobError = ''
    jobOutput.clear()
  })
  api.on('py/job-output', (o: { stream: string; text: string }) => jobOutput.add(o.stream, o.text))
  api.on('py/job-end', async (j: { name: string; error: string }) => {
    store.job = ''
    store.jobError = j.error === 'stopped' ? '' : j.error
    if (store.jobError) api.ui.toast('error', `${j.name} failed`, 'See Packages in the Python panel.')
    await load()
    store.environment++
    void restartServer()
    const done = waiting
    waiting = []
    for (const resolve of done) resolve(!j.error)
  })
}

// debugEnded is called as the debugger's session ends.
export function debugEnded() {
  if (!debugged) return
  debugged = false
  ended()
  refreshAll()
}

// job starts one and answers whether it succeeded.
export async function job(method: string, params?: unknown, retried = false): Promise<boolean> {
  let resolve!: (ok: boolean) => void
  const done = new Promise<boolean>((r) => (resolve = r))
  waiting.push(resolve)
  try {
    await call(method, params)
    return await done
  } catch (err) {
    waiting = waiting.filter((w) => w !== resolve)
    if (!retried && api.ui.failureOf(err).code === 'NEED_ENV' && (await offerEnvironment(err))) return job(method, params, true)
    if (api.ui.failureOf(err).code !== 'NEED_ENV') fail('Python', err)
    return false
  }
}

// offerEnvironment asks to make a .venv where there is none to install to.
async function offerEnvironment(err: unknown): Promise<boolean> {
  const said = api.ui.failureOf(err).message
  const answer = await api.ui.ask?.({
    title: 'Create a virtual environment?',
    message: [said, 'A .venv in the project keeps its packages apart from everything else.'],
    actions: [
      { id: 'create', label: 'Create .venv', primary: true },
      { id: 'pick', label: 'Choose an interpreter' },
    ],
  })
  if (answer === 'pick') show('environments')
  if (answer !== 'create') return false
  show('environments')
  return job('createEnvironment', { name: '.venv' }, true)
}

export async function saveFiles() {
  // The editor's session has it (0.2.0), though the type leaves it out.
  await (api.session as unknown as { saveAll?: () => Promise<void> }).saveAll?.()
}

const activeFile = () => {
  const tab = api.ui.activeTab()
  return isPython(tab) ? tab!.path : ''
}

export interface Target {
  name?: string // a configuration; the selected one by default
  file?: string // a file by itself, with name ''
}

const target = (t: Target) => ({ name: t.name ?? store.project?.selected ?? '', file: t.file ?? activeFile() })

// begun runs start, and once more after the user had a missing
// environment, or pytest, installed.
async function begun(title: string, start: () => Promise<unknown>): Promise<boolean> {
  try {
    await saveFiles()
    await start()
    return true
  } catch (err) {
    const f = api.ui.failureOf(err)
    let again = false
    if (f.code === 'NEED_ENV') again = await offerEnvironment(err)
    else if (f.code === 'NEED_SETUP') {
      const answer = await api.ui.ask?.({ title: 'Set up the uv project?', message: [f.message], actions: [{ id: 'sync', label: 'Run uv sync', primary: true }] })
      if (answer === 'sync') {
        show('packages')
        again = await job('sync')
      }
    } else if (f.code === 'NO_PYTEST') {
      const answer = await api.ui.ask?.({ title: 'Install pytest?', message: [f.message], actions: [{ id: 'install', label: 'Install pytest', primary: true }] })
      again = answer === 'install' && (await job('install', { names: ['pytest'], dev: true }))
    } else fail(title, err)
    if (!again) return false
    try {
      await start()
      return true
    } catch (err) {
      fail(title, err)
      return false
    }
  }
}

export const idle = () => !!store.project && !store.running && (!api.debug || api.debug.status() === 'idle')

export async function run(t: Target = {}) {
  if (!store.running && (await begun('Run', () => call('run', target(t))))) show('run')
}

export async function debug(t: Target = {}) {
  if (!api.debug) return api.ui.toast('error', 'Debugging needs a newer BMEditor.')
  await begun('Debug', async () => api.debug!.start(await call<DebugLaunch>('debugLaunch', target(t))))
}

export async function profile(mode: 'cpu' | 'mem', t: Target = {}) {
  if (!store.running && (await begun('Profile', () => call('profile', { ...target(t), mode })))) show('run')
}

export async function collectTests() {
  if (store.running) return
  begin([], true)
  await begun('Find tests', () => call('collectTests'))
}

export async function runTests(ids: string[] = []) {
  if (store.running) return
  if (await begun('Run tests', () => (begin(ids, false), call('runTests', { ids })))) show('tests')
  else ended()
}

export async function debugTests(ids: string[] = []) {
  if (!api.debug) return
  const ok = await begun('Debug tests', async () => {
    const launch = await call<DebugLaunch>('debugTests', { ids })
    begin(ids, false)
    debugged = await api.debug!.start(launch)
    if (!debugged) ended()
  })
  if (!ok) ended()
}

export async function stop() {
  await call(store.running ? 'stop' : 'stopJob').catch((err) => fail('Stop', err))
}

export async function select(name: string) {
  if (!store.project) return
  store.project.selected = name
  await call('select', { name }).catch((err) => fail('Select configuration', err))
}

// attach asks for host:port, or takes a process, and debugs it.
export async function attachPort() {
  const at = await api.ui.prompt?.({ title: 'Attach to a program started with python -m debugpy --listen 5678 app.py', placeholder: 'host:port', value: '127.0.0.1:5678' })
  if (!at) return
  const m = /^(?:(.+):)?(\d{1,5})$/.exec(at.trim())
  if (!m) return api.ui.toast('error', 'Give host:port, such as 127.0.0.1:5678')
  await start({ connect: { host: m[1] ?? '127.0.0.1', port: Number(m[2]) } }, at.trim())
}

export async function attachProcess(pid: number, title: string) {
  await start({ processId: pid }, title)
}

async function start(args: Record<string, unknown>, title: string) {
  try {
    await api.debug?.start({ adapter: 'debugpy', request: 'attach', title, args: { ...args, cwd: store.project?.root } })
  } catch (err) {
    fail('Attach', err)
  }
}

export async function createRequirements(from: 'top' | 'all' | 'imports') {
  try {
    const r = await call<{ text: string; unknown: string[] | null; broken: string[] | null }>('requirements', { from })
    if (r.unknown?.length || r.broken?.length) {
      const said = [r.unknown?.length ? `No package is known for: ${r.unknown.join(', ')}. Add them by hand.` : '', r.broken?.length ? `Not read, they do not parse: ${r.broken.join(', ')}` : ''].filter(Boolean)
      for (const s of said) api.ui.output(s, 'stderr')
      api.ui.toast('info', 'Some imports are not in the file', said.join('\n'))
    }
    let file = 'requirements.txt'
    if (store.project?.requirements.includes(file)) {
      const answer = await api.ui.ask?.({
        title: 'requirements.txt is there already',
        message: ['Replacing it loses what it says now.'],
        actions: [
          { id: 'beside', label: 'Write requirements.new.txt', primary: true },
          { id: 'replace', label: 'Replace' },
        ],
      })
      if (!answer) return
      if (answer === 'beside') file = 'requirements.new.txt'
    }
    const { path } = await call<{ path: string }>('writeRequirements', { file, text: r.text })
    await load()
    await api.session.openFile(path)
  } catch (err) {
    fail('Create requirements.txt', err)
  }
}

// installFor installs what an import needs, for the quick fix on it. A name
// that is not known is asked for: a guess could be a stranger's package.
export async function installFor(w: { module: string; package: string }) {
  if (store.job) return api.ui.toast('info', `${store.job} is still running`)
  const name = w.package || (await api.ui.prompt?.({ title: `The package that has ${w.module}`, placeholder: 'Its name on PyPI' }))?.trim()
  if (name && (await job('install', { names: [name] }))) api.ui.toast('info', `${name} is installed`)
}

export const installRequirements = (file: string) => job('installRequirements', { file })

export const selectedName = () => store.project?.selected || basename(activeFile()) || 'Python'
