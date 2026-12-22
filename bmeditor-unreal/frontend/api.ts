import { reactive } from 'vue'
import type { DebugLaunch, ExtensionAPI, Problem } from '../bmext/bmeditor'

// The editor's API, kept from activate for the components, and what the
// backend (cmd/unreal-host) says of the open project.
export let api: ExtensionAPI

export function setApi(a: ExtensionAPI) {
  api = a
}

export const panel = 'unreal'

export interface Project {
  name: string
  file: string
  dir: string
  plugin: string // the .uplugin, when it is one on its own
  association: string
  engine: string
  version: string
  installed: boolean
  targets: { name: string; type: string }[]
  modules: { name: string; dir: string }[]
  platform: string
  generated: boolean
  untouched: boolean
}

export interface Process {
  pid: number
  name: string
  path: string
  args: string
  ours: boolean
}

export type Tab = 'package' | 'attach' | 'class' | 'log'

const packageDefaults = {
  platform: '',
  configuration: 'Development',
  target: '',
  output: '',
  maps: '',
  clean: false,
  pak: true,
  distribution: false,
  prereqs: true,
  noDebugInfo: false,
  skipEditor: false,
  extra: '',
}
export type PackageOptions = typeof packageDefaults

export const store = reactive({
  project: null as Project | null,
  job: '', // package or generate, while it runs
  stopping: false,
  tab: 'package' as Tab,
  pack: { ...packageDefaults },
  packaged: false, // the last package succeeded
  processes: null as Process[] | null,
  listing: false,
})

export function call<T>(method: string, params?: unknown): Promise<T> {
  return api.call<T>(method, params)
}

export function fail(title: string, err: unknown) {
  const f = api.ui.failureOf(err)
  api.ui.output(`${title}: ${f.message}`, 'stderr')
  api.ui.toastFailure(title, f)
}

export function show(tab: Tab) {
  store.tab = tab
  api.ui.showPanel(panel)
  if (tab === 'attach') void listProcesses()
}

export const hasCode = () => !!store.project?.targets.some((t) => t.type === 'Editor')

export async function loadProject() {
  const folder = api.ide.folder
  const p = folder ? await call<Project | null>('project') : null
  if (folder !== api.ide.folder) return
  store.project = p
  if (p) loadPackage()
}

// The Package form's choices, kept for each project.
const packageKey = () => `bmeditor-unreal.package:${store.project?.file}`

function loadPackage() {
  let kept = {}
  try {
    kept = JSON.parse(localStorage.getItem(packageKey()) ?? '{}')
  } catch {
    // the defaults then
  }
  Object.assign(store.pack, packageDefaults, { platform: store.project!.platform }, kept)
}

function savePackage() {
  try {
    localStorage.setItem(packageKey(), JSON.stringify(store.pack))
  } catch {
    // only for this session
  }
}

// Jobs: Package and Generate Project Files, one at a time.

const problems = new Map<string, Problem>()

export function clearProblems() {
  problems.clear()
  api.ui.setProblems('unreal', [])
}

const ended: Record<string, { failed: string; passed: string }> = {
  package: { failed: 'Packaging failed', passed: 'Packaged' },
  generate: { failed: 'Generating the project files failed', passed: 'Project files generated' },
}

export function listen() {
  api.on('unreal/started', (s: { what: string }) => {
    store.job = s.what
    clearProblems()
  })
  api.on('unreal/output', (l: { stream: 'info' | 'stdout' | 'stderr'; text: string }) => api.ui.output(l.text, l.stream))
  api.on('unreal/problem', (p: Problem) => {
    // A header's message comes once from each file that includes it.
    const id = `${p.file}:${p.line}:${p.col}:${p.message}`
    if (problems.has(id)) return
    problems.set(id, p)
    api.ui.setProblems('unreal', [...problems.values()])
  })
  api.on('unreal/exit', (e: { what: string; error: string }) => {
    const stopped = store.stopping
    store.job = ''
    store.stopping = false
    if (stopped) return
    const note = ended[e.what]
    if (e.error) return api.ui.toast('error', note.failed, problems.size ? 'See Problems and Output.' : 'See Output.')
    if (e.what === 'package') store.packaged = true
    api.ui.toast('info', note.passed)
    if (e.what === 'generate') void generated()
  })
}

async function start(what: 'package' | 'generate', params?: unknown) {
  if (store.job) return
  store.job = what // until the backend says so itself
  api.ui.showOutput()
  try {
    await call(what, params)
  } catch (err) {
    store.job = ''
    fail(what === 'package' ? 'Cannot package' : 'Cannot generate the project files', err)
  }
}

export function pack() {
  savePackage()
  store.packaged = false
  return start('package', { ...store.pack })
}

export async function reveal() {
  await call('package.reveal', { ...store.pack }).catch((err) => fail('Open the package', err))
}

export async function stop() {
  store.stopping = true
  await call('stop').catch(() => {})
}

// The C/C++ extension's settings.

// wanted says that the project files are being generated for them.
let wanted = false

export const generate = () => {
  wanted = false
  return start('generate')
}

// setUp writes the C/C++ extension's settings, after the files they need.
export async function setUp() {
  if (!store.project) return
  if (!store.project.generated) {
    wanted = true
    await start('generate')
    return
  }
  await writeSettings()
}

async function generated() {
  await loadProject().catch(() => {})
  const p = store.project
  if (!p?.generated) return
  // Asked for, or a project that waited for its files.
  if (wanted || (p.untouched && (await automatic()))) await writeSettings()
  wanted = false
}

export const automatic = async () => (await api.settings().catch(() => null))?.values.autoSetup !== 'false'

async function writeSettings() {
  try {
    const changed = (await call<string[]>('setup')) ?? []
    if (!changed.length) return api.ui.toast('info', 'C/C++ is set up already')
    for (const c of changed) api.ui.output(`C/C++ setting: ${c}`)
    await loadProject()
    reload()
  } catch (err) {
    fail('Set up C/C++', err)
  }
}

// reload starts the window over: the editor reads a project's settings as
// it opens. Not over unsaved changes, or a program being debugged.
export const page = { reload: () => location.reload() }

function reload() {
  const busy = api.ide.tabs.some((t) => t.dirty) || (api.debug && api.debug.status() !== 'idle')
  if (busy) api.ui.toast('info', 'C/C++ is set up for Unreal', 'Reload the window for F5 to use it.')
  else page.reload()
}

// setUpNew sets a project up that opens for the first time.
export async function setUpNew() {
  const p = store.project
  if (!p?.untouched || !(await automatic())) return
  if (p.generated) return writeSettings()
  // A plugin's sources find no header of the engine without them, and
  // they go into its Intermediate folder.
  if (p.plugin && p.engine) return setUp()
  api.ui.toast('info', `${p.name} has no project files yet`, 'Unreal › Set Up C/C++ generates them, for IntelliSense and F5.')
}

export async function launch(game = false) {
  await call('launch', { game }).catch((err) => fail(game ? 'Play the game' : 'Open the Unreal Editor', err))
}

// Attaching: the C/C++ extension's debugger, on a program that runs.

export async function listProcesses(): Promise<Process[]> {
  store.listing = true
  try {
    store.processes = await call<Process[]>('processes')
  } catch (err) {
    store.processes = []
    fail('Find the Unreal programs that run', err)
  } finally {
    store.listing = false
  }
  return store.processes!
}

// attachAny attaches to the one program that has the project open; with
// several, or none, the panel shows what runs.
export async function attachAny() {
  const ours = (await listProcesses()).filter((p) => p.ours)
  if (ours.length === 1) return attach(ours[0])
  store.tab = 'attach'
  api.ui.showPanel(panel)
}

export async function attach(p: Process) {
  if (!api.debug) return
  try {
    const r = await call<{ launch: DebugLaunch; help: string }>('attach', p)
    if (!(await api.debug.start(r.launch)) && r.help) api.ui.toast('error', `Cannot attach to ${p.name}`, r.help)
  } catch (err) {
    fail('Attach', err)
  }
}
