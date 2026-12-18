import { reactive } from 'vue'
import type { Contributions, ExtensionAPI, Problem, Tab } from '../../bmext/bmeditor'
import type { Workspace } from '../api'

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

export function fake(kind = 'cpp', tabs: Tab[] = []): Fake {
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
    name: 'c',
    base: '/ext/c/',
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

// solution is a Visual Studio solution as the backend answers it: a
// solution folder with a library, the startup program with filters.
export function solution(): Workspace {
  return {
    system: 'msbuild',
    root: '/w',
    name: 'Game',
    solution: {
      path: '/w/Game.sln',
      name: 'Game',
      items: [
        {
          kind: 'folder',
          name: 'Libs',
          children: [
            {
              kind: 'project',
              name: 'Core',
              path: '/w/Core/Core.vcxproj',
              dir: '/w/Core',
              project: { id: 'Core', type: 'StaticLibrary', built: true, includeDirs: ['/w/Core/include'] },
              children: [{ kind: 'filter', name: 'src', dir: '/w/Core/src', children: [{ kind: 'file', name: 'core.cpp', path: '/w/Core/src/core.cpp' }] }],
            },
          ],
        },
        {
          kind: 'project',
          name: 'Game',
          path: '/w/Game/Game.vcxproj',
          dir: '/w/Game',
          project: { id: 'Game', type: 'Application', standard: 'c++20', built: true, defines: ['_DEBUG'] },
          children: [
            {
              kind: 'filter',
              name: 'Source Files',
              filter: 'Source Files',
              dir: '/w/Game/src',
              children: [
                {
                  kind: 'filter',
                  name: 'engine',
                  filter: 'Source Files\\engine',
                  dir: '/w/Game/src/engine/render',
                  children: [{ kind: 'filter', name: 'render', filter: 'Source Files\\engine\\render', dir: '/w/Game/src/engine/render', children: [{ kind: 'file', name: 'draw.cpp', path: '/w/Game/src/engine/render/draw.cpp' }] }],
                },
                { kind: 'file', name: 'main.cpp', path: '/w/Game/src/main.cpp' },
              ],
            },
            { kind: 'filter', name: 'Header Files', filter: 'Header Files', dir: '/w/Game/src', children: [{ kind: 'file', name: 'player.h', path: '/w/Game/src/player.h' }] },
          ],
        },
        { kind: 'project', name: 'Broken', path: '/w/Broken/Broken.vcxproj', error: 'cannot read' },
      ],
    },
    configurations: [
      { name: 'Debug', platform: 'x64' },
      { name: 'Release', platform: 'x64' },
    ],
    active: { name: 'Debug', platform: 'x64' },
    targets: [
      { id: 'Core', name: 'Core', runnable: false },
      { id: 'Game', name: 'Game', artifact: '/w/x64/Debug/Game', runnable: true },
    ],
    startup: 'Game',
    state: 'ready',
  }
}
