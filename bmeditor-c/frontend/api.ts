import { markRaw, reactive } from 'vue'
import type { ExtensionAPI } from '../bmext/bmeditor'
import { inMain } from './remote'

// The backend's model (internal/model), as the frontend gets it.

export interface Configuration {
  name: string
  platform?: string
}

export interface ProjectInfo {
  id?: string
  type?: string // Application, StaticLibrary, DynamicLibrary, Makefile, Utility
  toolset?: string
  standard?: string
  defines?: string[]
  includeDirs?: string[]
  output?: string
  references?: string[]
  built?: boolean
}

export interface Item {
  kind: 'folder' | 'project' | 'filter' | 'file'
  name: string
  path?: string
  children?: Item[]
  project?: ProjectInfo
  error?: string
  deferred?: boolean // its children come from projectItems when opened
  dir?: string // the folder on disk a project or filter is
  filter?: string // a Visual Studio filter's path, A\B
  linked?: boolean // a filter that is its folder (Unreal Engine's)
}

// Place is a row as the backend's file operations name it
// (internal/fileops.Node).
export interface Place {
  kind: 'project' | 'filter' | 'file'
  path?: string
  dir?: string
  filter?: string
  linked?: boolean
  project?: string // the path of the project it is in
}

export interface Solution {
  path?: string
  name: string
  items: Item[]
}

export interface Target {
  id: string
  name: string
  artifact?: string
  dir?: string
  args?: string[]
  runnable: boolean
}

export interface Workspace {
  system: 'msbuild' | 'cmake' | 'make' | 'loose' | string
  root: string
  name: string
  solution?: Solution
  configurations?: Configuration[]
  active: Configuration
  targets?: Target[]
  startup?: string
  state: 'ready' | 'unconfigured'
  problems?: string[]
}

// WorkspaceAnswer is what workspace, setConfiguration, setStartup and
// regenerate answer.
export interface WorkspaceAnswer {
  workspace: Workspace
  changed: boolean // the database changed: clangd starts again
  clangd: string // "" when it was not found
  debugger: string // gdb or lldb, "" when neither was found
  problem?: string
}

export let api: ExtensionAPI

export function setApi(value: ExtensionAPI) {
  api = value
}

export const store = reactive({
  workspace: null as Workspace | null,
  clangd: '',
  debugger: '',
  loading: false,
  error: '',
  // A job of the backend's: build, rebuild, clean, configure, run.
  job: '' as string,
  stopping: false,
  debugging: false,
  popup: false, // the Solution Explorer is a window of its own
  ui: { selected: null as Item | null },
})

export function label(c: Configuration): string {
  return c.platform ? `${c.name}|${c.platform}` : c.name
}

export function call<T>(method: string, params?: unknown): Promise<T> {
  return api.call<T>(method, params)
}

export function fail(title: string, err: unknown) {
  const failure = api.ui.failureOf(err)
  api.ui.output(`${title}: ${failure.message}`, 'stderr')
  api.ui.toastFailure(title, failure)
}

// The language servers, one clangd for both, that a new database restarts.
const languages = ['cpp', 'c', 'c-header', 'cpp-header']

// restartClangd starts clangd again, on a database that changed: the
// backend's wrapper replays the open files.
export async function restartClangd() {
  if (!api.lsp) return
  for (const language of languages) {
    try {
      await api.lsp.request(language, 'bmeditor/restart')
      return
    } catch {
      // that language's server is not running; the other is the same one
    }
  }
}

// take keeps a backend answer: the workspace is large and only replaced,
// so Vue does not watch inside it.
export function take(a: WorkspaceAnswer, restart = true) {
  store.workspace = a.workspace ? markRaw(a.workspace) : null
  store.clangd = a.clangd
  store.debugger = a.debugger
  store.error = ''
  if (a.problem) api.ui.output(a.problem, 'stderr')
  if (restart && a.changed) void restartClangd()
}

let loads = 0

// loadWorkspace reads the folder; restart says a database that changed
// restarts clangd (a new folder starts its own). It answers whether it
// restarted it.
export async function loadWorkspace(restart = false): Promise<boolean> {
  if (inMain('loadWorkspace', restart)) return false
  const mine = ++loads
  if (!api.ide.folder) {
    store.workspace = null
    return false
  }
  store.loading = true
  try {
    const a = await call<WorkspaceAnswer>('workspace')
    if (mine !== loads) return false
    take(a, restart)
    return restart && a.changed
  } catch (err) {
    if (mine !== loads) return false
    store.workspace = null
    const failure = api.ui.failureOf(err)
    store.error = failure.message
    // A folder of no C or C++ is no failure: the extension stays out of it.
    if (failure.code !== 'NO_PROJECT') fail('C/C++', err)
    return false
  } finally {
    if (mine === loads) store.loading = false
  }
}

export async function setConfiguration(c: Configuration) {
  if (inMain('setConfiguration', c)) return
  try {
    take(await call<WorkspaceAnswer>('setConfiguration', { configuration: c.name, platform: c.platform ?? '' }))
  } catch (err) {
    fail('Switch configuration', err)
  }
}

export async function setStartup(target: string) {
  if (inMain('setStartup', target)) return
  try {
    take(await call<WorkspaceAnswer>('setStartup', { target }), false)
  } catch (err) {
    fail('Set startup project', err)
  }
}

export async function regenerate() {
  if (inMain('regenerate')) return
  try {
    const a = await call<WorkspaceAnswer>('regenerate')
    take(a, false)
    await restartClangd()
    api.ui.toast('info', 'IntelliSense regenerated', a.changed ? 'clangd restarted on the new database.' : 'clangd restarted.')
  } catch (err) {
    fail('Regenerate IntelliSense', err)
  }
}

export function startupTarget(): Target | undefined {
  const ws = store.workspace
  return ws?.targets?.find((t) => t.id === ws.startup)
}

export function sep(): string {
  return store.workspace?.root.includes('\\') ? '\\' : '/'
}

export function basename(path: string): string {
  return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)
}

export async function openPath(path: string) {
  await api.session.openFile(path)
}
