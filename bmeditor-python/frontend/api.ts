import { reactive, shallowReactive } from 'vue'
import type { ExtensionAPI, Tab } from '../bmext/bmeditor'
import { action, notice, popped, popup, say, tell, type Notice, type Question } from './remote'

// What the backend answers (cmd/python-host), and what the views share.

export interface Interpreter {
  path: string
  version: string
  minor: string
  prefix: string
  venv: boolean
  pip: boolean
  pytest: boolean
  conda: boolean
  kind: string
  local: boolean
}

export type Kind = 'file' | 'module' | 'pytest' | 'django' | 'flask' | 'fastapi' | 'script' | 'command'

export interface Configuration {
  name: string
  kind: Kind
  target?: string
  args?: string
  env?: string[]
  envFile?: string
  cwd?: string
  pythonArgs?: string
  origin?: '' | 'found' | 'task' // '' is the project's own file
}

export interface Project {
  root: string
  python: boolean
  interpreter: Interpreter | null
  problem?: string
  manager: 'uv project' | 'uv pip' | 'pip'
  configurations: Configuration[]
  configProblem?: string
  selected: string
  level?: string // of warnings, '' for the setting's
  requirements: string[]
  missing: string[]
  setup?: boolean // a uv project whose .venv is not there yet
  framework: string
  running: string
  job: string
  changed: boolean
}

export type View = 'run' | 'packages' | 'environments' | 'tests' | 'configurations' | 'profile' | 'more'

export let api: ExtensionAPI

export function setApi(value: ExtensionAPI) {
  api = value
}

export const store = reactive({
  project: null as Project | null,
  view: 'run' as View,
  running: '', // run, tests, collect or profile
  title: '',
  job: '', // a job on the environment
  jobError: '',
  jobDone: '', // the job that ended last, until its line is closed
  jobLog: false, // Packages shows what the job printed rather than the list
  debugging: false, // the main window's debugger, as its popup knows it
  docked: false, // in the bottom panel rather than a window of its own
  wanted: false, // something of Python's was shown, in a project of another kind
  question: null as Question | null,
  notice: null as Notice | null,
  environment: 0, // rises when the packages may have changed
})

export const panel = 'python'

// show brings a view up, in the panel's own window or where it is docked.
export function show(view: View) {
  store.view = view
  if (api.ui.inPopup) return
  store.wanted = true
  if (docked()) {
    api.ui.showPanel(panel)
    return
  }
  tell({ view })
  api.ui.openPopup!(popup).catch(() => {
    store.docked = true // this once: no window could be opened
    api.ui.showPanel(panel)
  })
}

// docked says whether the panel shows at the bottom: when the user put it
// there, or the editor has no popups. Else its tab there opens the window.
export const docked = () => store.docked || !api.ui.openPopup

const dockedKey = 'bmeditor-python.docked'

export function recallDocked() {
  try {
    store.docked = localStorage.getItem(dockedKey) === '1'
  } catch {
    // no storage: the window
  }
}

function setDocked(on: boolean) {
  store.docked = on
  try {
    localStorage.setItem(dockedKey, on ? '1' : '')
  } catch {
    // for this session, then
  }
}

export const openWindow = action('openWindow', async () => {
  setDocked(false)
  show(store.view)
})
export const dock = action('dock', async (view: View) => {
  setDocked(true)
  if (popped()) await api.ui.closePopup?.(popup)
  show(view)
})

export function call<T = unknown>(method: string, params?: unknown): Promise<T> {
  return api.call<T>(method, params)
}

export function fail(title: string, err: unknown) {
  const failure = api.ui.failureOf(err)
  api.ui.output(`${title}: ${failure.message}`, 'stderr')
  notice({ bad: true, title, text: failure.message })
  api.ui.toastFailure(title, failure)
}

// A popup knows of a tab only its file.
export const isPython = (tab: Tab | undefined): boolean => (tab?.language ? tab.language === 'python' : /\.pyw?$/.test(tab?.path ?? ''))

export function basename(path: string): string {
  return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)
}

export function relative(path: string): string {
  const root = store.project?.root ?? ''
  return root && (path.startsWith(root + '/') || path.startsWith(root + '\\')) ? path.slice(root.length + 1) : path
}

export function absolute(path: string): string {
  return /^([/\\]|[A-Za-z]:)/.test(path) || !store.project ? path : `${store.project.root}/${path}`
}

export function open(path: string, line = 0) {
  if (!path || path.startsWith('<')) return
  void api.session.openFile(absolute(path), line > 0 ? { line, col: 1 } : undefined)
}

// restartServer starts basedpyright and Ruff again: they read the
// interpreter, its packages and the settings when they start.
export const restartServer = action('restartServer', async () => {
  await api.lsp?.request('python', 'bmeditor/restart').catch(() => {}) // not running: it reads them when it does
})

let loads = 0
const told = new Set<string>()

export async function load(): Promise<void> {
  const mine = ++loads
  if (!api.ide.folder) {
    store.project = null
    return
  }
  try {
    const p = await call<Project>('project')
    if (mine !== loads) return
    store.project = p
    if (p.changed) void restartServer()
    if (p.configProblem) api.ui.output(p.configProblem, 'stderr')
    if (api.ui.inPopup) return // the main window says the rest
    if (p.setup && !told.has(p.root)) {
      told.add(p.root)
      say('info', 'This project’s packages are not installed yet', 'Python panel: Set up')
    } else if (p.python && p.missing.length && p.interpreter?.local && !told.has(p.root)) {
      told.add(p.root)
      say('info', `${p.missing.length} of the project's requirements ${p.missing.length === 1 ? 'is' : 'are'} not installed`, 'Python panel, Packages: Install them')
    }
  } catch (err) {
    if (mine !== loads) return
    store.project = null
    if (api.ui.failureOf(err).code !== 'NO_FOLDER') fail('Python', err)
  }
}

// Terminal text: lines as a terminal leaves them, with a \r going back to
// the line's start (a progress bar) and colours taken out.
export interface Line {
  id: number
  stream: string
  text: string
}

const most = 5000

export class Log {
  lines = shallowReactive<Line[]>([])

  // set takes the lines of another window's log.
  set(lines: Line[]) {
    this.clear()
    this.lines.push(...lines)
    this.seq = lines[lines.length - 1]?.id ?? 0
  }

  private seq = 0
  private open = false // the last line has not ended
  private back = false // a \r came: what follows writes over the line
  private held = '' // an escape sequence cut in two

  clear() {
    this.lines.splice(0)
    this.open = this.back = false
    this.held = ''
  }

  add(stream: string, text: string) {
    text = this.held + text
    this.held = ''
    const cut = /\x1b(\[[0-9;?]*)?$/.exec(text)
    if (cut) {
      this.held = cut[0]
      text = text.slice(0, cut.index)
    }
    text = text.replace(/\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]/g, '')
    for (const part of text.split(/(\r?\n|\r)/)) {
      if (part === '') continue
      if (part === '\r') this.back = true
      else if (part === '\n' || part === '\r\n') {
        if (!this.open) this.put(stream, '')
        this.open = this.back = false
      } else this.put(stream, part)
    }
    if (this.lines.length > most) this.lines.splice(0, this.lines.length - most)
  }

  private put(stream: string, text: string) {
    const last = this.lines[this.lines.length - 1]
    if (this.open && last && (last.stream === stream || this.back)) {
      this.lines[this.lines.length - 1] = { ...last, text: this.back ? text + last.text.slice(text.length) : last.text + text }
    } else this.lines.push({ id: ++this.seq, stream, text })
    this.open = true
    this.back = false
  }
}

export const output = new Log()
export const jobOutput = new Log()

// places are the files a line of output names: a traceback's, or
// path.py:12 as pytest and most tools write it.
export function places(text: string): { text: string; file?: string; line?: number }[] {
  const out: { text: string; file?: string; line?: number }[] = []
  const at = /File "([^"<>]+)", line (\d+)|((?:[A-Za-z]:)?[\w./\\-]+\.pyi?):(\d+)/g
  let from = 0
  for (const m of text.matchAll(at)) {
    if (m.index > from) out.push({ text: text.slice(from, m.index) })
    out.push({ text: m[0], file: m[1] ?? m[3], line: Number(m[2] ?? m[4]) })
    from = m.index + m[0].length
  }
  if (from < text.length || !out.length) out.push({ text: text.slice(from) })
  return out
}
