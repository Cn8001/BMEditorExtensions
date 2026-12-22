import { reactive } from 'vue'
import type { Contributions, ExtensionAPI, Problem, Tab } from '../../bmext/bmeditor'

// A stand-in for the editor's API: what the extension registers, calls,
// shows and listens to, kept for the tests to look at.

export interface Fake {
  api: ExtensionAPI
  registered: Contributions[]
  calls: { method: string; params: unknown }[]
  answers: Record<string, (params: any) => unknown>
  listeners: Record<string, ((p: any) => void)[]>
  lspListeners: string[]
  lspHandlers: Record<string, ((p: any) => void)[]>
  lspRequests: { language: string; method: string; params: unknown }[]
  problems: Record<string, Problem[]>
  toasts: string[]
  output: string[]
  debugStarts: unknown[]
  notify(method: string, params: unknown): void
}

export function tab(path: string, language: string): Tab {
  return { id: 'tab:' + path, path, name: path.split('/').pop()!, language, version: 1, dirty: false }
}

export function fake(kind = 'python', tabs: Tab[] = []): Fake {
  const f: Fake = {
    registered: [],
    calls: [],
    answers: {},
    listeners: {},
    lspListeners: [],
    lspHandlers: {},
    lspRequests: [],
    problems: {},
    toasts: [],
    output: [],
    debugStarts: [],
    notify(method, params) {
      for (const fn of f.listeners[method] ?? []) fn(params)
    },
    api: undefined as unknown as ExtensionAPI,
  }
  const ide = reactive({ folder: '/w', activeId: tabs[0]?.id ?? '', tabs, settingsOpen: false, project: { kind }, sidebarOpen: false, sidebarView: '', explorerAlt: '' })
  const call = (method: string, params?: unknown) => {
    f.calls.push({ method, params })
    const answer = f.answers[method]
    const p = answer ? Promise.resolve().then(() => answer(params)) : Promise.reject({ code: 'NO_METHOD', message: method })
    return Object.assign(p, { cancel() {} })
  }
  f.api = {
    version: 1,
    name: 'python',
    base: '/ext/python/',
    register: (c: Contributions) => void f.registered.push(c),
    call: call as ExtensionAPI['call'],
    on: (method: string, fn: (p: any) => void) => {
      ;(f.listeners[method] ??= []).push(fn)
      return () => {}
    },
    settings: async () => ({ values: {}, secrets: {} }),
    session: {
      tab: (id: string) => ide.tabs.find((t) => t.id === id),
      textOf: () => '',
      stateOf: () => undefined,
      dispatchTo: () => {},
      reconfigureLanguage: () => {},
      activate: () => {},
      goto: () => {},
      openFile: async () => {},
    },
    ide,
    ui: {
      toast: (_kind: string, title: string) => void f.toasts.push(title),
      toastFailure: (title: string) => void f.toasts.push(title),
      failureOf: (err: any) => ({ code: err?.code ?? 'ERROR', message: err?.message ?? String(err) }),
      setProblems: (key: string, problems: Problem[]) => void (f.problems[key] = problems),
      showPanel: () => {},
      activeTab: () => ide.tabs.find((t) => t.id === ide.activeId),
      openSettings: () => {},
      output: (text: string) => void f.output.push(text),
      showOutput: () => {},
    },
    paths: { relativeTo: (root: string, path: string) => path.slice(root.length + 1) },
    components: { CodeView: {} as any },
    theme: { palette: {} },
    debug: {
      start: async (l: unknown) => {
        f.debugStarts.push(l)
        return true
      },
      status: () => 'idle',
    },
    lsp: {
      request: async (language: string, method: string, params?: unknown) => {
        f.lspRequests.push({ language, method, params })
        return null as any
      },
      on: (language: string, method: string, fn: (p: any) => void) => {
        f.lspListeners.push(`${language} ${method}`)
        ;(f.lspHandlers[`${language} ${method}`] ??= []).push(fn)
        return () => {}
      },
    },
  } as unknown as ExtensionAPI
  return f
}

