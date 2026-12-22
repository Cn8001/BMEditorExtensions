import type { Contributions, ExtensionAPI, Tab } from '../bmext/bmeditor'
import { watch } from 'vue'
import { api, call, fail, loadWorkspace, regenerate, restartClangd, setApi, setConfiguration, setStartup, store } from './api'
import { move, newFile, newFolder, remove, rename } from './fileops'
import { setInactive, type Region } from './inactive'
import { canRun, clearProblems, debug, listenJobs, start, startupName, stop } from './jobs'
import { isCFamily, languageIds, languages } from './languages'
import { follow, popup, serve, tell } from './remote'
import SolutionExplorer from './SolutionExplorer.vue'

export const views = { solution: 'c-solution' }

// ours says whether the open folder is the extension's: a C or C++ kind,
// or a folder of no kind where the backend found a build system. Another
// language's project with a stray .c file keeps its own toolbar.
export function ours(): boolean {
  const kind = (api.ide.project as { kind?: string } | null | undefined)?.kind
  if (kind === 'c' || kind === 'cpp') return true
  return kind === 'empty' && !!store.workspace && store.workspace.system !== 'loose'
}

const idle = () => ours() && !!store.workspace && !store.job && !store.debugging
const cmake = () => store.workspace?.system === 'cmake'

// showSolution shows the Solution Explorer where the setting puts it: beside
// the files, or in a window of its own.
export function showSolution() {
  if (store.popup) {
    void api.ui.openPopup!(popup).catch((err) => fail('Solution Explorer', err))
    return
  }
  api.ide.sidebarOpen = true
  api.ide.sidebarView = 'explorer'
  api.ide.explorerAlt = views.solution
}

export function fileUri(path: string): string {
  const p = path.replace(/\\/g, '/')
  return 'file://' + (p.startsWith('/') ? '' : '/') + encodeURI(p).replace(/#/g, '%23').replace(/\?/g, '%3F')
}

export function uriPath(uri: string): string {
  let p = decodeURIComponent(uri.replace(/^file:\/\//, ''))
  if (/^\/[A-Za-z]:/.test(p)) p = p.slice(1)
  return p
}

function samePath(a: string, b: string): boolean {
  const norm = (s: string) => s.replace(/\\/g, '/').toLowerCase()
  return norm(a) === norm(b)
}

// switchSourceHeader opens the header of a source, or the source of a
// header: Rider's and Visual Studio's Alt+O, from clangd.
export async function switchSourceHeader(tab: Tab) {
  if (!api.lsp) return api.ui.toast('error', 'Switching header and source needs BMEditor 0.1.10 or later.')
  try {
    const uri = await api.lsp.request<string | null>(tab.language, 'textDocument/switchSourceHeader', { uri: fileUri(tab.path) })
    if (!uri) return api.ui.toast('info', `No ${/\.(h|hh|hpp|hxx|h\+\+|inl)$/i.test(tab.path) ? 'source' : 'header'} found for ${tab.name}.`)
    await api.session.openFile(uriPath(uri))
  } catch (err) {
    fail('Switch header/source', err)
  }
}

// formatTab formats with clang-format through the backend: for an editor
// that cannot format through clangd.
async function formatTab(tab: Tab) {
  try {
    const text = api.session.textOf(tab.id)
    const r = await call<{ text: string }>('format', { path: tab.path, text })
    if (r.text !== text) api.session.dispatchTo(tab.id, { changes: { from: 0, to: text.length, insert: r.text } })
  } catch (err) {
    fail('Format', err)
  }
}

// keydown takes only Alt+O, and Shift+Alt+F on editors without LSP
// formatting, in a C or C++ tab: every other key is the editor's.
export function keydown(e: KeyboardEvent): boolean {
  const tab = api.ui.activeTab()
  if (!isCFamily(tab) || e.ctrlKey || e.metaKey || !e.altKey) return false
  if (!e.shiftKey && e.code === 'KeyO') {
    void switchSourceHeader(tab!)
    return true
  }
  if (e.shiftKey && e.code === 'KeyF' && !api.lsp) {
    void formatTab(tab!)
    return true
  }
  return false
}

// inactive dims what clangd says the preprocessor leaves out, in the tab
// of the file it is about.
// seen are the notifications handled: the C, C++ and header languages
// share one clangd, so each of their listeners hears the same one.
const seen = new WeakSet<object>()

function inactive(p: { textDocument: { uri: string }; regions: Region[] }) {
  if (seen.has(p)) return
  seen.add(p)
  const path = uriPath(p.textDocument.uri)
  const tab = api.ide.tabs.find((t) => samePath(t.path, path))
  if (tab) api.session.dispatchTo(tab.id, { effects: setInactive.of(p.regions) })
}

let formatOnSave = false
let clangdSettings = ''

// place moves the Solution Explorer to its window or back beside the files.
let placed = false

function place(own: boolean) {
  const moved = placed && own !== store.popup
  placed = true
  store.popup = own
  if (own && api.ide.explorerAlt === views.solution) api.ide.explorerAlt = ''
  if (!own && api.ui.popupOpen?.(popup)) void api.ui.closePopup?.(popup)
  if (moved && ours() && store.workspace) showSolution()
}

async function readSettings(): Promise<boolean> {
  const s = await api.settings().catch(() => null)
  if (!s) return false
  formatOnSave = s.values.formatOnSave === 'true'
  place(s.values.solutionExplorerPopup === 'true' && !!api.ui.openPopup)
  const clangd = JSON.stringify(Object.entries(s.values).filter(([k]) => /^(clangdPath|clangdArgs|clangTidy|headerInsertion|completionStyle|inactiveRegions)/.test(k)).sort())
  const changed = clangdSettings !== '' && clangd !== clangdSettings
  clangdSettings = clangd
  return changed
}

function popups(): Contributions['popups'] {
  return [{ id: popup, title: 'Solution Explorer', component: SolutionExplorer, width: 380, height: 720 }]
}

export function contributions(): Contributions {
  return {
    languages,
    sidebar: [{ id: views.solution, label: 'Solution Explorer', icon: 'list-tree', component: SolutionExplorer, replaces: 'explorer', when: () => ours() && !!store.workspace && !store.popup }],
    popups: popups(),
    project: {
      when: ours,
      label: 'C/C++',
      logo: api.base + 'icon.svg',
      run: { label: 'Run', icon: 'play', title: () => `Build and run ${startupName()} (Ctrl+F5)`, run: () => start('run'), enabled: () => idle() && canRun() },
      debug: { label: 'Debug', icon: 'debug-alt', title: () => `Build and debug ${startupName()} (F5)`, run: () => debug(), enabled: () => idle() && canRun() && !!api.debug },
      build: { label: 'Build', icon: 'package', title: () => `Build ${store.workspace?.name ?? ''} in ${store.workspace?.active.name ?? ''} (Ctrl+Shift+B)`, run: () => start('build'), enabled: idle },
      menu: [
        { label: 'Rebuild', icon: 'refresh', run: () => start('rebuild'), enabled: idle },
        { label: 'Clean', icon: 'trash', run: () => start('clean'), enabled: idle },
        { label: 'Configure (CMake)', icon: 'gear', run: () => start('configure'), enabled: () => idle() && cmake() },
        { label: 'Regenerate IntelliSense', icon: 'sync', title: 'Write the compilation database again and restart clangd', run: regenerate, enabled: idle },
        { label: 'Solution Explorer', icon: 'list-tree', run: showSolution },
        { label: 'Show Output', icon: 'output', run: () => api.ui.showOutput?.() },
      ],
      stop: { run: stop, enabled: () => !!store.job },
    },
    commands: [
      { id: 'c-build', label: 'C/C++: Build', icon: 'package', kbd: 'Ctrl+Shift+B', when: idle, run: () => start('build') },
      { id: 'c-rebuild', label: 'C/C++: Rebuild', icon: 'refresh', when: idle, run: () => start('rebuild') },
      { id: 'c-clean', label: 'C/C++: Clean', icon: 'trash', when: idle, run: () => start('clean') },
      { id: 'c-configure', label: 'C/C++: Configure (CMake)', icon: 'gear', when: () => idle() && cmake(), run: () => start('configure') },
      { id: 'c-run', label: 'C/C++: Run Startup Project', icon: 'play', kbd: 'Ctrl+F5', when: () => idle() && canRun(), run: () => start('run') },
      { id: 'c-debug', label: 'C/C++: Debug Startup Project', icon: 'debug-alt', kbd: 'F5', when: () => idle() && canRun() && !!api.debug, run: () => debug() },
      { id: 'c-stop', label: 'C/C++: Stop', icon: 'debug-stop', when: () => !!store.job, run: stop },
      { id: 'c-regenerate', label: 'C/C++: Regenerate IntelliSense', icon: 'sync', when: idle, run: regenerate },
      { id: 'c-restart-clangd', label: 'C/C++: Restart clangd', icon: 'debug-restart', when: () => !!store.clangd && !!api.lsp, run: restartClangd },
      { id: 'c-solution', label: 'C/C++: Solution Explorer', icon: 'list-tree', kbd: 'Ctrl+Alt+L', when: () => ours() && !!store.workspace, run: showSolution },
      { id: 'c-switch-header', label: 'C/C++: Switch Header/Source', icon: 'arrow-swap', kbd: 'Alt+O', when: () => isCFamily(api.ui.activeTab()) && !!api.lsp, run: () => switchSourceHeader(api.ui.activeTab()!) },
      { id: 'c-output', label: 'C/C++: Show Output', icon: 'output', when: ours, run: () => api.ui.showOutput?.() },
    ],
    keydown,
    shortcuts: [['Switch header/source', 'Alt+O']],
    formatOnSave: (tab) => formatOnSave && isCFamily(tab),
    reset: () => {
      store.workspace = null
      store.error = ''
      store.job = ''
      store.debugging = false
      store.ui.selected = null
      clearProblems()
    },
  }
}

// The editor calls this once, when it starts, with its API (bmext/bmeditor.d.ts).
export default function activate(editor: ExtensionAPI) {
  setApi(editor)
  // The popup's window is only the view.
  if (editor.ui.inPopup) {
    editor.register({ popups: popups() })
    follow()
    return
  }
  serve({ loadWorkspace, setConfiguration, setStartup, regenerate, start, debug, newFile, newFolder, rename, remove, move })
  placed = false
  listenJobs()
  if (editor.lsp) {
    for (const id of languageIds) editor.lsp.on(id, 'textDocument/inactiveRegions', inactive)
    // clangd was installed (c-host lsp does it when there is none): the
    // workspace's answer now has it, and the notice that it is missing goes.
    editor.lsp.on('cpp', 'bmeditor/clangdInstalled', () => void loadWorkspace())
  }
  editor.register(contributions())
  const settled = readSettings()
  watch(() => [store.workspace, store.clangd, store.loading, store.debugging, store.popup], tell)
  watch(() => editor.ide.folder, () => void loadWorkspace(), { immediate: true })
  // A C or C++ project opens in the Solution Explorer, as in Visual Studio
  // and Rider; once a folder, so the files stay where the user goes back to
  // them. Another language's project (C#'s) keeps its own Explorer.
  let shown = ''
  watch(
    () => (ours() && store.workspace ? store.workspace.root : ''),
    (root) => {
      if (!root || root === shown) return
      shown = root
      void settled.then(showSolution)
    },
    { immediate: true },
  )
  // Settings closed: the project's may have changed, and clangd's too.
  watch(
    () => editor.ide.settingsOpen,
    async (open) => {
      if (open || !editor.ide.folder) return
      const clangd = await readSettings()
      // A database that changed restarts clangd; so do its own settings.
      const changed = await loadWorkspace(true)
      if (clangd && !changed) await restartClangd()
    },
  )
}
