import { api } from './api'

// The panel can be a popup, a window of its own. That window runs only this
// extension, with a store of its own, and has no debugger, no language
// server and no place to ask a question: what its buttons do is done in the
// main window. The two talk through the backend, whose notifications reach
// every window, so both follow what runs by themselves.

export const popup = 'panel'

const actions: Record<string, (...args: any[]) => unknown> = {}
const waiting = new Map<string, (result: unknown) => void>()
let seq = 0

// action is fn in the main window; in the popup it asks the main window
// for it, and answers what it answered there.
export function action<A extends unknown[], R>(name: string, fn: (...args: A) => Promise<R>): (...args: A) => Promise<R> {
  actions[name] = fn as never
  return (...args) => {
    if (!api.ui.inPopup) return fn(...args)
    const id = `${name}-${++seq}-${Math.random()}`
    return new Promise((resolve, reject) => {
      waiting.set(id, resolve as never)
      api.call('ui.do', { id, name, args }).catch((err) => {
        waiting.delete(id)
        reject(err)
      })
    })
  }
}

// serve runs in the main window: it does what the popup asks.
export function serve() {
  api.on('py/do', async (a: { id: string; name: string; args: unknown[] }) => {
    let result: unknown = null
    try {
      result = await actions[a.name]?.(...a.args)
    } catch {
      // the action has told the user why
    }
    void api.call('ui.did', { id: a.id, result: result ?? null }).catch(() => {})
  })
}

// follow runs in the popup.
export function follow(told: (what: Told) => void) {
  api.on('py/did', (d: { id: string; result: unknown }) => {
    waiting.get(d.id)?.(d.result)
    waiting.delete(d.id)
  })
  api.on('py/told', told)
}

// Told is what only the main window knows.
export interface Told {
  view?: string
  debugging?: boolean
  begin?: [ids: string[], collect: boolean]
  ended?: boolean
  profile?: unknown // null when it was closed
}

export const popped = () => !api.ui.inPopup && !!api.ui.popupOpen?.(popup)

export function tell(what: Told) {
  if (popped()) void api.call('ui.tell', what).catch(() => {})
}
