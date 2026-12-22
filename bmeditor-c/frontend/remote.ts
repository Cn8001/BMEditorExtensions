import { api, call, store, take, type WorkspaceAnswer } from './api'

// The Solution Explorer can be a popup, a window of its own. That window
// runs only this extension, with a store of its own, and has no clangd, no
// debugger and no Output: what its rows do is done in the main window, and
// the main window tells it when what it shows has changed. The two talk
// through the backend, whose notifications reach every window.

export const popup = 'solution'

// inMain asks the main window to run one of its actions, and answers
// whether it did: false is the main window itself, which goes on.
export function inMain(action: string, ...args: unknown[]): boolean {
  if (!api.ui.inPopup) return false
  void call('ui.do', { action, args }).catch(() => {})
  return true
}

const actions: Record<string, (...args: any[]) => unknown> = { tell }

// serve runs in the main window: it does what the popup asks.
export function serve(more: Record<string, (...args: any[]) => unknown>) {
  Object.assign(actions, more)
  api.on('c/do', (a: { action: string; args?: unknown[] }) => void actions[a.action]?.(...(a.args ?? [])))
}

// tell says to the popup that the workspace or the state changed.
export function tell() {
  if (!store.popup) return
  void call('ui.tell', { debugging: store.debugging, loading: store.loading }).catch(() => {})
}

interface View extends WorkspaceAnswer {
  job: string
}

// follow keeps the popup on what the main window has.
export function follow() {
  let asked = 0
  const refresh = async () => {
    const mine = ++asked
    try {
      const v = await call<View>('view')
      if (mine !== asked) return
      take({ ...v, problem: undefined }, false)
      store.job = v.job
    } catch (err) {
      if (mine !== asked) return
      store.workspace = null
      store.error = api.ui.failureOf(err).message
    }
  }
  api.on('c/view', (s: { debugging: boolean; loading: boolean }) => {
    store.debugging = s.debugging
    store.loading = s.loading
    if (!s.loading) void refresh()
  })
  api.on('c/started', (s: { what: string }) => (store.job = s.what))
  api.on('c/exit', () => (store.job = ''))
  void refresh()
  inMain('tell')
}
