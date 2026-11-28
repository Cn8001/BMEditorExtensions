import { reactive } from 'vue'
import type { ExtensionAPI } from '../bmext/bmeditor'

export let api: ExtensionAPI

export function setApi(value: ExtensionAPI) {
  api = value
}

export interface Config {
  compiler: string
  includeDirs: string[]
  linkDirs: string[]
  libraries: string[]
  compilerArgs: string[]
  linkerArgs: string[]
  output: string
}

export interface Entry {
  name: string
  path: string
  dir: boolean
  files?: Entry[]
}

export interface Workspace {
  name: string
  root: string
  config: Config
  toolchain: {
    executable: string
    includeDirs: string[]
    libraryDirs: string[]
    error?: string
  }
  entries: Entry[]
}

export interface BuildResult {
  command: string
  output: string
}

export interface RunResult {
  build: BuildResult
  command: string
  output: string
}

export const store = reactive({
  workspace: null as Workspace | null,
  loading: false,
  saving: false,
  building: false,
  running: false,
  error: '',
})

export function call<T>(method: string, params?: unknown): Promise<T> {
  return api.call<T>(method, params)
}

export function fail(title: string, err: unknown) {
  const failure = api.ui.failureOf(err)
  api.ui.output(`${title}: ${failure.message}`, 'stderr')
  api.ui.toastFailure(title, failure)
}

export async function loadWorkspace() {
  if (!api.ide.folder) {
    store.workspace = null
    return
  }
  store.loading = true
  try {
    store.workspace = await call<Workspace>('workspace')
    store.error = ''
  } catch (err) {
    store.workspace = null
    store.error = api.ui.failureOf(err).message
    fail('C project', err)
  } finally {
    store.loading = false
  }
}

export function absolutePath(path: string): string {
  const root = store.workspace?.root ?? api.ide.folder
  return root.endsWith('/') || root.endsWith('\\') ? root + path : `${root}/${path}`
}

export function lines(value: string[]): string {
  return value.join('\n')
}

export function list(value: string): string[] {
  return value.split(/\r?\n/).map((part) => part.trim()).filter(Boolean)
}
