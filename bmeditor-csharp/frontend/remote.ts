import { watch } from 'vue'
import { api, call, clear, loadSolution, setShowGenerated, store, type Workspace } from './api'

// The Solution Explorer can be a popup, a window of its own. That window
// runs only this extension, with a store of its own. It reads the solution
// and changes files through the backend itself, but the open folder's
// state, the tabs and their text are the main window's: that one tells the
// popup what they are, and does what the popup asks to them. The two talk
// through the backend, whose notifications reach every window.

export const popup = 'solution'

interface View {
  workspace: Workspace | null
  solutions: string[]
  solutionPath: string
  showGenerated: boolean
  newScriptDir: string
  inspected: { id: string; text: string } | null
}

// inMain asks the main window to run one of its actions, and answers
// whether it did: false is the main window itself, which goes on.
export function inMain(action: string, ...args: unknown[]): boolean {
  if (!api.ui.inPopup) return false
  void call('ui.do', { action, args }).catch(() => {})
  return true
}

// inspectable says whether the Inspector has a form for the file.
export function inspectable(path = ''): boolean {
  return /\.(asmdef|asmref)$/i.test(path) || /[\\/]package\.json$/i.test(path)
}

const activeTab = () => (api.ide.activeId ? api.session.tab(api.ide.activeId) : undefined)

// textOf is a tab's text, which only the main window has: in the popup,
// what it said of the tab the Inspector shows.
export function textOf(id: string): string {
  if (!api.ui.inPopup) return api.session.textOf(id)
  return store.inspected?.id === id ? store.inspected.text : ''
}

// replaceText makes a tab's text to, as one edit, if it still is from.
export function replaceText(id: string, from: string, to: string) {
  if (inMain('replaceText', id, from, to)) {
    // A second change may come before the main window's answer.
    store.inspected = { id, text: to }
    return
  }
  const state = api.session.stateOf(id)
  if (state?.doc.toString() !== from) return tell()
  api.session.dispatchTo(id, { changes: { from: 0, to: state.doc.length, insert: to } })
}

// tell says to the popup what the main window has.
function tell() {
  if (!store.popup) return
  const tab = activeTab()
  const view: View = {
    workspace: store.workspace,
    solutions: store.solutions,
    solutionPath: store.solutionPath,
    showGenerated: store.showGenerated,
    newScriptDir: store.ui.newScriptDir,
    inspected: tab && inspectable(tab.path) ? { id: tab.id, text: api.session.textOf(tab.id) } : null,
  }
  void call('ui.tell', view).catch(() => {})
}

// serve runs in the main window: it does what the popup asks, and tells it
// when what it shows has changed.
export function serve(more: Record<string, (...args: any[]) => unknown>) {
  const actions: Record<string, (...args: any[]) => unknown> = {
    tell,
    replaceText,
    setShowGenerated,
    setSolution: (path: string) => (store.solutionPath = path),
    tookNewScript: () => (store.ui.newScriptDir = ''),
    ...more,
  }
  api.on('csharp/do', (a: { action: string; args?: unknown[] }) => void actions[a.action]?.(...(a.args ?? [])))
  watch(
    () => [store.popup, store.workspace, store.solutions.join('\n'), store.solutionPath, store.showGenerated, store.ui.newScriptDir, api.ide.activeId, inspectable(activeTab()?.path) && activeTab()?.version],
    tell,
  )
}

// follow runs in the popup: it keeps its store on what the main window has.
export function follow() {
  let path = '' // the solution both windows are on
  api.on('csharp/view', (v: View) => {
    const moved = v.workspace?.root !== store.workspace?.root
    const before = store.solutionPath
    if (moved) clear()
    path = v.solutionPath
    Object.assign(store, { workspace: v.workspace, solutions: v.solutions, solutionPath: v.solutionPath, showGenerated: v.showGenerated, inspected: v.inspected })
    // The tree reads a solution when its path changes; another folder's can
    // have the same one, none.
    if (moved && v.workspace && v.solutionPath === before) void loadSolution()
    if (v.newScriptDir) {
      store.ui.newScriptDir = v.newScriptDir
      inMain('tookNewScript')
    }
  })
  watch(
    () => store.solutionPath,
    (p) => {
      if (p === path) return
      path = p
      inMain('setSolution', p)
    },
  )
  inMain('tell')
}
