import type { DebugLaunch } from '../bmext/bmeditor'
import { api, basename, call, fail, isPython, jobOutput, load, output, relative, restartServer, show, store, type Configuration, type Interpreter, type Line, type View } from './api'
import { profiles, type Profile } from './profile'
import { begin as beginTests, ended as endedTests, hear, tests, type Test, type TestEvent } from './tests'
import { refreshAll } from './languages'
import { action, ask, follow, prompt, say, serve, tell, type Question, type Told } from './remote'

// What the backend runs: a program (run, tests, profile), and a job on the
// environment (an install). It answers at once and tells how it goes.

let waiting: ((ok: boolean) => void)[] = []
const begin = (ids: string[], collect: boolean) => {
  beginTests(ids, collect)
  tell({ begin: [ids, collect] })
}
const ended = () => {
  endedTests()
  tell({ ended: true })
}

let debugged = false // tests run in the debugger: they end with its session

export function listen() {
  if (api.ui.inPopup) follow(told)
  else serve()
  api.on('py/changed', async (c: { environment: boolean }) => {
    await load()
    if (!c.environment) return
    store.environment++
    if (!api.ui.inPopup) void restartServer()
  })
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
    if (api.ui.inPopup) return
    refreshAll()
    show('profile')
  })
  api.on('py/exit', (e: { what: string; code: number; error: string }) => {
    store.running = ''
    output.add(e.code ? 'stderr' : 'info', `\n${e.error || `Finished with exit code ${e.code}`}\n`)
    if (e.what === 'tests' || e.what === 'collect') {
      endedTests()
      refreshAll()
    }
  })
  api.on('py/job', (j: { name: string }) => {
    store.job = j.name
    store.jobError = store.jobDone = ''
    store.jobLog = true
    jobOutput.clear()
  })
  api.on('py/job-output', (o: { stream: string; text: string }) => jobOutput.add(o.stream, o.text))
  api.on('py/job-end', async (j: { name: string; error: string }) => {
    store.job = ''
    store.jobError = j.error === 'stopped' ? '' : j.error
    store.jobDone = j.error === 'stopped' ? '' : j.name
    store.jobLog = !!store.jobError
    if (!j.error) setTimeout(() => store.jobDone === j.name && !store.job && (store.jobDone = ''), 8000)
    if (store.jobError && !api.ui.inPopup) say('error', `${j.name} failed`, 'See Packages in the Python panel.')
    await load()
    store.environment++
    if (!api.ui.inPopup) void restartServer()
    const done = waiting
    waiting = []
    for (const resolve of done) resolve(!j.error)
  })
}

// snapshot is what a popup that opens did not hear itself.
interface Snapshot {
  view: View
  running: string
  title: string
  job: string
  jobError: string
  jobDone: string
  jobLog: boolean
  debugging: boolean
  output: Line[]
  jobOutput: Line[]
  tests: Test[]
  broken: { id: string; text: string }[]
  collected: boolean
  profile: Profile | null
  question: Question | null
}

const snapshot = action('snapshot', async (): Promise<Snapshot> => ({
  view: store.view,
  running: store.running,
  title: store.title,
  job: store.job,
  jobError: store.jobError,
  jobDone: store.jobError && store.jobDone,
  jobLog: store.jobLog,
  debugging: debugging(),
  output: [...output.lines],
  jobOutput: [...jobOutput.lines],
  tests: [...tests.all.values()],
  broken: tests.broken,
  collected: tests.collected,
  profile: profiles.current,
  question: store.question,
}))

// catchUp fills a popup's store as its window opens.
export async function catchUp() {
  const s = await snapshot()
  Object.assign(store, { view: s.view, running: s.running, title: s.title, job: s.job, jobError: s.jobError, jobDone: s.jobDone, jobLog: s.jobLog, debugging: s.debugging, question: s.question })
  output.set(s.output)
  jobOutput.set(s.jobOutput)
  tests.all = new Map(s.tests.map((t) => [t.id, t]))
  tests.broken = s.broken
  tests.collected = s.collected
  profiles.current = s.profile
}

function told(t: Told) {
  if (t.view) store.view = t.view as View
  if (t.debugging !== undefined) store.debugging = t.debugging
  if (t.begin) beginTests(...t.begin)
  if (t.ended) endedTests()
  if (t.question !== undefined) store.question = t.question
  if (t.notice) store.notice = t.notice
  if (t.profile !== undefined) profiles.current = t.profile as Profile | null
}

export const setProfile = action('setProfile', async (p: Profile | null) => {
  profiles.current = p
  tell({ profile: p })
})

// debugEnded is called as the debugger's session ends.
export function debugEnded() {
  if (!debugged) return
  debugged = false
  ended()
  refreshAll()
}

// job starts one and answers whether it succeeded.
export const job = action('job', async (method: string, params?: unknown, retried = false): Promise<boolean> => {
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
})

// offerEnvironment asks to make a .venv where there is none to install to.
async function offerEnvironment(err: unknown): Promise<boolean> {
  const said = api.ui.failureOf(err).message
  const answer = await ask({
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

export const saveFiles = action('saveFiles', async () => {
  // The editor's session has it (0.2.0), though the type leaves it out.
  await (api.session as unknown as { saveAll?: () => Promise<void> }).saveAll?.()
})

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
      const answer = await ask({ title: 'Set up the uv project?', message: [f.message], actions: [{ id: 'sync', label: 'Run uv sync', primary: true }] })
      if (answer === 'sync') {
        show('packages')
        again = await job('sync')
      }
    } else if (f.code === 'NO_PYTEST') {
      const answer = await ask({ title: 'Install pytest?', message: [f.message], actions: [{ id: 'install', label: 'Install pytest', primary: true }] })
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

const debugging = () => (api.ui.inPopup ? store.debugging : !!api.debug && api.debug.status() !== 'idle')

export const idle = () => !!store.project && !store.running && !debugging()

export const run = action('run', async (t: Target = {}) => {
  if (!store.running && (await begun('Run', () => call('run', target(t))))) show('run')
})

export const debug = action('debug', async (t: Target = {}) => {
  if (!api.debug) return say('error', 'Debugging needs a newer BMEditor.')
  await begun('Debug', async () => api.debug!.start(await call<DebugLaunch>('debugLaunch', target(t))))
})

export const profile = action('profile', async (mode: 'cpu' | 'mem', t: Target = {}) => {
  if (!store.running && (await begun('Profile', () => call('profile', { ...target(t), mode })))) show('run')
})

export const collectTests = action('collectTests', async () => {
  if (store.running) return
  begin([], true)
  await begun('Find tests', () => call('collectTests'))
})

export const runTests = action('runTests', async (ids: string[] = []) => {
  if (store.running) return
  if (await begun('Run tests', () => (begin(ids, false), call('runTests', { ids })))) show('tests')
  else ended()
})

export const debugTests = action('debugTests', async (ids: string[] = []) => {
  if (!api.debug) return
  const ok = await begun('Debug tests', async () => {
    const launch = await call<DebugLaunch>('debugTests', { ids })
    begin(ids, false)
    debugged = await api.debug!.start(launch)
    if (!debugged) ended()
  })
  if (!ok) ended()
})

export const stop = action('stop', async () => {
  await call(store.running ? 'stop' : 'stopJob').catch((err) => fail('Stop', err))
})

// A program can run while a job does: each has a Stop of its own.
export const stopJob = action('stopJob', async () => {
  await call('stopJob').catch((err) => fail('Stop', err))
})

export const select = action('select', async (name: string) => {
  if (!store.project) return
  store.project.selected = name
  await call('select', { name }).catch((err) => fail('Select configuration', err))
})

// attach asks for host:port, or takes a process, and debugs it.
export const attachPort = action('attachPort', async () => {
  const at = await prompt({ title: 'Attach to a program started with python -m debugpy --listen 5678 app.py', placeholder: 'host:port', value: '127.0.0.1:5678' })
  if (!at) return
  const m = /^(?:(.+):)?(\d{1,5})$/.exec(at.trim())
  if (!m) return say('error', 'Give host:port, such as 127.0.0.1:5678')
  await start({ connect: { host: m[1] ?? '127.0.0.1', port: Number(m[2]) } }, at.trim())
})

export const attachProcess = action('attachProcess', async (pid: number, title: string) => {
  await start({ processId: pid }, title)
})

async function start(args: Record<string, unknown>, title: string) {
  try {
    await api.debug?.start({ adapter: 'debugpy', request: 'attach', title, args: { ...args, cwd: store.project?.root } })
  } catch (err) {
    fail('Attach', err)
  }
}

export const createRequirements = action('createRequirements', async (from: 'top' | 'all' | 'imports') => {
  try {
    const r = await call<{ text: string; unknown: string[] | null; broken: string[] | null }>('requirements', { from })
    if (r.unknown?.length || r.broken?.length) {
      const said = [r.unknown?.length ? `No package is known for: ${r.unknown.join(', ')}. Add them by hand.` : '', r.broken?.length ? `Not read, they do not parse: ${r.broken.join(', ')}` : ''].filter(Boolean)
      for (const s of said) api.ui.output(s, 'stderr')
      say('info', 'Some imports are not in the file', said.join('\n'))
    }
    let file = 'requirements.txt'
    if (store.project?.requirements.includes(file)) {
      const answer = await ask({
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
})

// installFor installs what an import needs, for the quick fix on it. A name
// that is not known is asked for: a guess could be a stranger's package.
export const installFor = action('installFor', async (w: { module: string; package: string }) => {
  if (store.job) return say('info', `${store.job} is still running`)
  const name = w.package || (await prompt({ title: `The package that has ${w.module}`, placeholder: 'Its name on PyPI' }))?.trim()
  if (name && (await job('install', { names: [name] }))) say('info', `${name} is installed`)
})

export const installRequirements = (file: string) => job('installRequirements', { file })

// labelOf names what a configuration runs: the open file by its name.
export function labelOf(c: Configuration): string {
  if (c.target !== '${file}' || c.origin !== 'found') return c.name
  const file = basename(activeFile())
  return file ? `${file} (open file)` : 'The open file'
}

export const selectedName = () => {
  const c = store.project?.configurations.find((x) => x.name === store.project!.selected)
  return c ? labelOf(c) : basename(activeFile()) || 'Python'
}

// The environments' actions, which ask before they remove anything.

export const useInterpreter = action('useInterpreter', async (path: string) => {
  await call('setInterpreter', { path }).catch((err) => fail('Use interpreter', err)) // py/changed does the rest
})

export const setLevel = action('setLevel', async (level: string) => {
  await call('setLevel', { level }).catch((err) => fail('Warnings', err)) // py/changed does the rest
})

export const browseInterpreter = action('browseInterpreter', async () => {
  const path = await prompt({ title: 'Path of a Python, or of an environment’s folder', placeholder: '/path/to/python' })
  if (path) await useInterpreter(path.trim())
})

async function sure(title: string, message: string, label: string) {
  return (await ask({ title, message: [message], actions: [{ id: 'yes', label, primary: true }] })) === 'yes'
}

export const createEnvironment = action('createEnvironment', async (name: string, python: string, there: boolean) => {
  if (there && !(await sure(`${name} is there already`, 'Recreating it removes every package in it.', 'Recreate'))) return
  await job('createEnvironment', { name, python, recreate: there })
})

export const recreateEnvironment = action('recreateEnvironment', async (i: Interpreter) => {
  const name = relative(i.prefix)
  if (await sure(`Recreate ${name}?`, 'This removes every package in it. Install the requirements again after.', 'Recreate')) await job('createEnvironment', { name, python: i.path, recreate: true })
})

export const deleteEnvironment = action('deleteEnvironment', async (i: Interpreter) => {
  if (await sure(`Delete ${relative(i.prefix)}?`, `This deletes the folder ${i.prefix} with every package in it.`, 'Delete')) await call('deleteEnvironment', { prefix: i.prefix }).catch((err) => fail('Delete environment', err))
})

export const openProfile = action('openProfile', async () => {
  const file = await prompt({ title: 'A py-spy recording made with --format raw', value: `${store.project?.root}/profile.txt` })
  if (!file) return
  try {
    await setProfile(await call<Profile>('openProfile', { file }))
  } catch (err) {
    fail('Open profile', err)
  }
})

// The status bar's item: the Python in use, and a list to change it from.

export function interpreterText(): string {
  if (store.job) return `${store.job}…` // seen in the editor while the panel is elsewhere
  const i = store.project?.interpreter
  if (!i) return 'Python: none'
  return `${i.version}${i.venv || i.conda ? ` (${basename(i.prefix)})` : ''}`
}

export async function interpreterItems() {
  const { found } = await call<{ found: Interpreter[] | null }>('interpreters')
  const now = store.project?.interpreter?.path
  const rows = (found ?? []).map((i) => ({
    id: i.path,
    label: `Python ${i.version}${i.venv || i.conda ? ` (${basename(i.prefix)})` : ''}`,
    detail: `${i.kind}  ${relative(i.path)}`,
    icon: i.path === now ? 'check' : 'blank',
  }))
  return [
    ...rows,
    ...(store.project?.setup ? [{ id: 'sync', label: 'Set up with uv sync', detail: 'Creates .venv', icon: 'sync' }] : [{ id: 'create', label: 'Create an environment…', icon: 'add' }]),
    { id: 'browse', label: 'Enter a path…', icon: 'folder-opened' },
  ]
}

export async function pickInterpreter(id: string) {
  if (id === 'sync') {
    show('packages')
    await job('sync')
  } else if (id === 'create') show('environments')
  else if (id === 'browse') await browseInterpreter()
  else await useInterpreter(id)
}
