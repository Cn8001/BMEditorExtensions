import { watch } from 'vue'
import { api, store } from './api'

// The panel is a popup, a window of its own, unless it is docked. That
// window runs only this extension, with a store of its own, and has no
// debugger and no language server: what its buttons do is done in the main
// window, which asks its questions in the popup. The two talk through the backend, whose notifications reach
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
  watch(popped, (open) => open || answered(null))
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
  question?: Question | null
  notice?: Notice
}

export const popped = () => !api.ui.inPopup && !!api.ui.popupOpen?.(popup)

export function tell(what: Told) {
  if (popped()) void api.call('ui.tell', what).catch(() => {})
}

// A question of the main window's, shown in the popup while it is open: the
// editor's own box would be in the window behind it.
export interface Question {
  title: string
  message: string[]
  actions: { id: string; label: string; primary?: boolean }[]
  input?: { value: string; placeholder?: string } // asks for a line of text
}

export interface Notice {
  bad: boolean
  title: string
  text: string
}

let asked: ((answer: string | null) => void) | null = null

function answered(value: string | null) {
  const resolve = asked
  asked = store.question = null
  tell({ question: null })
  resolve?.(value)
}

function inPopup(question: Question): Promise<string | null> {
  answered(null)
  return new Promise((resolve) => {
    asked = resolve
    store.question = question // for a popup that is still opening
    tell({ question })
    void api.ui.openPopup?.(popup) // to the front
  })
}

export const answer = action('answer', async (value: string | null) => answered(value))

export async function ask(spec: Omit<Question, 'input'>): Promise<string | null> {
  return popped() ? inPopup(spec) : ((await api.ui.ask?.(spec)) ?? null)
}

export async function prompt(spec: { title: string; placeholder?: string; value?: string }): Promise<string | null> {
  if (!popped()) return (await api.ui.prompt?.(spec)) ?? null
  return inPopup({ title: spec.title, message: [], actions: [{ id: 'ok', label: 'OK', primary: true }], input: { value: spec.value ?? '', placeholder: spec.placeholder } })
}

// say tells the user something in the editor, and in the popup too.
export function say(kind: 'info' | 'error', title: string, text = '') {
  notice({ bad: kind === 'error', title, text })
  api.ui.toast(kind, title, text || undefined)
}

export function notice(n: Notice) {
  if (api.ui.inPopup) store.notice = n
  else tell({ notice: n })
}
