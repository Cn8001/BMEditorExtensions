import { watch } from 'vue'
import type { Contributions, ExtensionAPI, ProjectAction } from '../bmext/bmeditor'
import { api, docked, isPython, jobOutput, load, openWindow, output, panel, recallDocked, restartServer, setApi, show, store } from './api'
import { attachPort, catchUp, collectTests, createRequirements, debug, debugEnded, debugTests, idle, installFor, installRequirements, interpreterItems, interpreterText, labelOf, listen, pickInterpreter, profile, run, runTests, select, selectedName, stop } from './jobs'
import { languages, refreshAll } from './languages'
import { profiles } from './profile'
import PythonPanel from './PythonPanel.vue'
import { popped, popup, tell } from './remote'
import { resetTests } from './tests'

// ours says whether the open folder is the extension's: its own kind, or a
// folder of no kind with Python in it. A stray script does not take over a
// C or web project's toolbar.
export function ours(): boolean {
  const kind = (api.ide.project as { kind?: string } | null | undefined)?.kind
  if (kind === 'python') return true
  return (!kind || kind === 'empty') && !!store.project?.python
}

const tabShown = () => (ours() || store.wanted) && !popped()

const ready = () => ours() && idle()
const python = () => ours() || isPython(api.ui.activeTab())
const file = () => isPython(api.ui.activeTab()) && idle()
const thisFile = () => ({ name: '', file: api.ui.activeTab()?.path })

// The arrow beside Debug: what to run, where there is a choice, and the
// panel. Everything else is on the panel's More page and in the palette.
function menu(): ProjectAction[] {
  const p = store.project
  const list = p?.configurations ?? []
  return [
    ...(list.length > 1 ? list : []).map((c) => ({
      label: labelOf(c),
      icon: c.name === p!.selected ? 'check' : 'blank',
      run: () => select(c.name),
    })),
    { label: 'Packages', icon: 'package', title: 'Install and remove', run: () => show('packages') },
    { label: 'More…', icon: 'ellipsis', title: 'Run options, Python versions, slow code', run: () => show('more') },
  ]
}

// Status is an item of the status bar, at its right: a click lists what
// items answers, and pick gets the id of the chosen. BMEditor after 0.2.1
// shows it; an older one leaves it out.
interface Status {
  id: string
  text: () => string
  title?: () => string
  warn?: () => boolean
  when?: () => boolean
  items: () => Promise<{ id: string; label: string; detail?: string; icon?: string }[]>
  pick: (id: string) => unknown
}

const popups = [{ id: popup, title: 'Python', component: PythonPanel, width: 900, height: 420 }]

export function contributions(): Contributions & { status: Status[] } {
  return {
    popups,
    status: [
      {
        id: 'interpreter',
        text: interpreterText,
        title: () => (store.project?.setup ? 'Not set up yet' : `Python: ${store.project?.interpreter?.path ?? 'none'}`) + '\nClick to change',
        warn: () => !store.project?.interpreter || !!store.project.setup,
        when: () => !!store.project && python(),
        items: interpreterItems,
        pick: pickInterpreter,
      },
    ],
    languages,
    // The editor leaves out a panel with no label: while it is open in a
    // window of its own, and in a project with no Python.
    panels: [{ id: panel, get label() { return tabShown() ? 'Python' : '' }, component: PythonPanel, busy: () => !!store.running || !!store.job }],
    project: {
      when: ours,
      label: 'Python',
      logo: api.base + 'icon.svg',
      run: { label: 'Run', icon: 'play', title: () => `Run ${selectedName()} (Ctrl+F5)`, run: () => run(), enabled: ready },
      debug: { label: 'Debug', icon: 'debug-alt', title: () => `Debug ${selectedName()} (F5)`, run: () => debug(), enabled: ready },
      test: { label: 'Test', icon: 'beaker', title: () => `Run every test (${store.project?.framework || 'pytest or unittest'})`, run: () => runTests(), enabled: ready },
      get menu() {
        return menu()
      },
      stop: { run: stop, enabled: () => !!store.running || !!store.job },
    },
    commands: [
      { id: 'py-run', label: 'Python: Run', icon: 'play', kbd: 'Ctrl+F5', when: ready, run: () => run() },
      { id: 'py-debug', label: 'Python: Debug', icon: 'debug-alt', kbd: 'F5', when: ready, run: () => debug() },
      { id: 'py-run-file', label: 'Python: Run This File', icon: 'play', kbd: 'Ctrl+Shift+F10', when: file, run: () => run(thisFile()) },
      { id: 'py-debug-file', label: 'Python: Debug This File', icon: 'debug-alt', when: file, run: () => debug(thisFile()) },
      { id: 'py-stop', label: 'Python: Stop', icon: 'debug-stop', when: () => !!store.running || !!store.job, run: stop },
      { id: 'py-test', label: 'Python: Run All Tests', icon: 'beaker', when: ready, run: () => runTests() },
      { id: 'py-collect', label: 'Python: Find Tests', icon: 'refresh', when: ready, run: () => (show('tests'), collectTests()) },
      { id: 'py-profile', label: 'Python: Profile Time', icon: 'flame', when: ready, run: () => profile('cpu') },
      { id: 'py-memory', label: 'Python: Profile Memory', icon: 'graph', when: ready, run: () => profile('mem') },
      { id: 'py-attach', label: 'Python: Attach to host:port', icon: 'plug', when: () => python() && idle(), run: attachPort },
      { id: 'py-debug-tests', label: 'Python: Debug All Tests', icon: 'debug-alt', when: ready, run: () => debugTests() },
      { id: 'py-packages', label: 'Python: Packages', icon: 'package', when: python, run: () => show('packages') },
      { id: 'py-environments', label: 'Python: Select Interpreter', icon: 'vm', when: python, run: () => show('environments') },
      { id: 'py-configurations', label: 'Python: Edit Run Configurations', icon: 'settings', when: python, run: () => show('configurations') },
      { id: 'py-install', label: 'Python: Install requirements.txt', icon: 'cloud-download', when: () => ours() && !!store.project?.requirements.length && !store.job, run: () => (show('packages'), installRequirements(store.project!.requirements.find((f) => f === 'requirements.txt') ?? store.project!.requirements[0])) },
      { id: 'py-requirements', label: 'Python: Create requirements.txt from Imports', icon: 'new-file', when: () => python() && !!store.project?.interpreter, run: () => createRequirements('imports') },
      { id: 'py-window', label: 'Python: Open the Panel in a Window', icon: 'link-external', when: () => python() && !!api.ui.openPopup, run: openWindow },
      { id: 'py-restart', label: 'Python: Restart Language Server', icon: 'debug-restart', when: python, run: restartServer },
    ],
    keydown(e) {
      if (!e.ctrlKey || !e.shiftKey || e.altKey || e.metaKey || e.code !== 'F10' || !file()) return false
      void run(thisFile())
      return true
    },
    shortcuts: [['Run this Python file', 'Ctrl+Shift+F10']],
    formatOnSave: (tab) => formatOnSave && isPython(tab),
    reset() {
      store.project = null
      store.wanted = false
      output.clear()
      jobOutput.clear()
      profiles.current = null
      resetTests()
    },
  }
}

let formatOnSave = false

async function readSettings() {
  const s = await api.settings().catch(() => null)
  if (!s) return
  formatOnSave = s.values.formatOnSave === 'true'
}

export default function activate(editor: ExtensionAPI) {
  setApi(editor)
  listen()
  if (editor.ui.inPopup) {
    editor.register({ popups })
    void catchUp().catch(() => {})
    watch(() => [editor.ide.folder, editor.ide.settingsOpen], () => void load(), { immediate: true })
    return
  }
  recallDocked()
  editor.register(contributions())
  void readSettings()
  editor.lsp?.on('python', 'bmeditor/pythonToolsInstalled', () => void load())
  editor.lsp?.on('python', 'bmeditor/installPackage', installFor)
  watch(() => editor.ide.folder, () => void load(), { immediate: true })
  watch(
    () => editor.ide.settingsOpen,
    (open) => {
      if (open) return
      void readSettings()
      void load()
    },
  )
  watch(
    () => editor.debug?.status(),
    (now, before) => {
      tell({ debugging: !!now && now !== 'idle' })
      if (now === 'idle' && before && before !== 'idle') debugEnded()
    },
  )
  watch(() => profiles.current, refreshAll)
  // A tab that goes leaves the bottom panel on another.
  const bottom = editor.ide as { panel?: { tab: string } }
  watch(
    () => !tabShown() && bottom.panel?.tab === panel,
    (gone) => {
      if (gone) bottom.panel!.tab = 'problems'
    },
    { immediate: true },
  )
  // Unless it is docked, its tab opens the window, and the bottom panel
  // stays on what it showed.
  watch(
    () => bottom.panel?.tab,
    (now, before) => {
      if (now !== panel || docked()) return
      bottom.panel!.tab = before || 'problems'
      show(store.view)
    },
  )
  // Another project, with no Python in it, was opened.
  watch(
    () => !!store.project && !ours() && !store.wanted,
    (gone) => {
      if (gone && popped()) void editor.ui.closePopup?.(popup)
    },
  )
}
