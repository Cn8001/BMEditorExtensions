import { reactive } from 'vue'
import type { ExtensionAPI, Tab } from '../../bmext/bmeditor'
import type { Solution } from '../api'

// A stand-in for the editor's API: what the extension calls and shows,
// kept for the tests to look at.

export interface Fake {
  api: ExtensionAPI
  calls: { method: string; params: unknown }[]
  answers: Record<string, (params: any) => unknown>
  toasts: string[]
  opened: string[]
}

export function tab(path: string, language = 'csharp'): Tab {
  return { id: 'tab:' + path, path, name: path.split('/').pop()!, language, version: 1, dirty: false } as Tab
}

export function fake(tabs: Tab[] = []): Fake {
  const f: Fake = { calls: [], answers: {}, toasts: [], opened: [], api: undefined as unknown as ExtensionAPI }
  const ide = reactive({ folder: '/w', activeId: '', tabs, settingsOpen: false })
  const call = (method: string, params?: unknown) => {
    f.calls.push({ method, params })
    const answer = f.answers[method]
    const p = answer ? Promise.resolve().then(() => answer(params)) : Promise.reject({ code: 'NO_METHOD', message: method })
    return Object.assign(p, { cancel() {} })
  }
  f.api = {
    version: 1,
    name: 'csharp',
    base: '/ext/csharp/',
    register: () => {},
    call,
    on: () => () => {},
    settings: async () => ({ values: {}, secrets: {} }),
    session: {
      tab: (id: string) => ide.tabs.find((t) => t.id === id),
      textOf: () => '',
      stateOf: () => undefined,
      openFile: async (path: string) => void f.opened.push(path),
    },
    ide,
    ui: {
      toast: (_kind: string, title: string) => void f.toasts.push(title),
      toastFailure: (title: string) => void f.toasts.push(title),
      failureOf: (err: any) => ({ code: err?.code ?? 'ERROR', message: err?.message ?? String(err) }),
      setProblems: () => {},
      activeTab: () => ide.tabs.find((t) => t.id === ide.activeId),
      output: () => {},
    },
    paths: { relativeTo: (root: string, path: string) => (path.startsWith(root + '/') ? path.slice(root.length + 1) : path) },
  } as unknown as ExtensionAPI
  return f
}

// solution is a Unity project's solution as the backend answers it: one
// project, its scripts in Assets/Scripts and a folder under it.
export function solution(): Solution {
  return {
    path: '/w/Game.sln',
    name: 'Game',
    items: [
      {
        kind: 'project',
        name: 'Assembly-CSharp',
        path: '/w/Assembly-CSharp.csproj',
        project: {
          path: '/w/Assembly-CSharp.csproj',
          name: 'Assembly-CSharp',
          files: [
            { rel: 'Assets/Scripts/Player.cs', path: '/w/Assets/Scripts/Player.cs', kind: 'compile' },
            { rel: 'Assets/Scripts/AI/Enemy.cs', path: '/w/Assets/Scripts/AI/Enemy.cs', kind: 'compile' },
            { rel: 'Assets/Art/Notes.txt', path: '/w/Assets/Art/Notes.txt', kind: 'none' },
          ],
        },
      },
    ],
  }
}
