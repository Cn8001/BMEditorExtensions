import { watch } from 'vue'
import type { Contributions, ExtensionAPI, ProjectAction } from '../bmext/bmeditor'
import { api, isPython, jobOutput, load, openWindow, output, panel, restartServer, setApi, show, store } from './api'
import { attachPort, catchUp, collectTests, createRequirements, debug, debugEnded, idle, installFor, installRequirements, interpreterItems, interpreterText, listen, pickInterpreter, profile, run, runTests, select, selectedName, stop } from './jobs'
import { languages, refreshAll, setLens } from './languages'
import { profiles } from './profile'
import PythonPanel from './PythonPanel.vue'
import { popup, tell } from './remote'
import { resetTests } from './tests'

// ours says whether the open folder is the extension's: its own kind, or a
// folder of no kind with Python in it. A stray script does not take over a
// C or web project's toolbar.
export function ours(): boolean {
  const kind = (api.ide.project as { kind?: string } | null | undefined)?.kind
  if (kind === 'python') return true
  return (!kind || kind === 'empty') && !!store.project?.python
}

const ready = () => ours() && idle()
const python = () => ours() || isPython(api.ui.activeTab())
const file = () => isPython(api.ui.activeTab()) && idle()
const thisFile = () => ({ name: '', file: api.ui.activeTab()?.path })

function menu(): ProjectAction[] {
  const p = store.project
  const rows: ProjectAction[] = (p?.configurations ?? []).map((c) => ({
    label: c.name,
    icon: c.name === p!.selected ? 'check' : c.origin === 'task' ? 'terminal' : 'blank',
    title: c.origin === 'task' ? 'pyproject.toml' : [c.kind, c.target].filter(Boolean).join(' '),
    run: () => select(c.name),
  }))
  return [
    ...rows,
    { label: 'Edit Configurations…', icon: 'settings', run: () => show('configurations') },
    { label: 'Profile Time', icon: 'flame', title: selectedName, run: () => profile('cpu'), enabled: ready },
    { label: 'Profile Memory', icon: 'graph', title: selectedName, run: () => profile('mem'), enabled: ready },
    { label: 'Attach to host:port…', icon: 'plug', run: attachPort, enabled: ready },
    { label: 'Attach to a Process…', icon: 'server-process', run: () => show('profile') },
    { label: 'Packages', icon: 'package', run: () => show('packages') },
    { label: 'Environments', icon: 'vm', title: () => (p?.setup ? 'Not set up' : p?.interpreter ? `Python ${p.interpreter.version}` : 'None'), run: () => show('environments') },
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
        title: () => (store.project?.setup ? 'This uv project has no .venv yet' : `Python: ${store.project?.interpreter?.path ?? 'none'}`) + '\nClick to change',
        warn: () => !store.project?.interpreter || !!store.project.setup,
        when: () => !!store.project && python(),
        items: interpreterItems,
        pick: pickInterpreter,
      },
    ],
    languages,
    panels: [{ id: panel, label: 'Python', component: PythonPanel, busy: () => !!store.running || !!store.job }],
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
  setLens(s.values.testLens !== 'false')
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
}
