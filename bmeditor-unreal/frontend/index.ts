import { watch } from 'vue'
import type { ExtensionAPI } from '../bmext/bmeditor'
import { attachAny, clearProblems, fail, generate, hasCode, launch, listen, loadProject, panel, setApi, setUp, setUpNew, show, stop, store } from './api'
import { languages } from './languages'
import { clearLog, listenLog } from './log'
import UnrealMenu from './UnrealMenu.vue'
import UnrealPanel from './UnrealPanel.vue'

// Unreal projects, beside the C/C++ extension: that one keeps the files,
// the toolbar, F5 and the debugger. No project kind and, but for .uproject
// and .uplugin, no language is declared here, which would take them from it.
export default function activate(a: ExtensionAPI) {
  setApi(a)
  listen()
  listenLog()
  const open = () => !!store.project
  const game = () => open() && !store.project!.plugin
  const code = () => open() && hasCode()
  const idle = () => open() && !store.job
  a.register({
    languages,
    toolbar: UnrealMenu,
    panels: [{ id: panel, label: 'Unreal', component: UnrealPanel, busy: () => !!store.job }],
    commands: [
      { id: 'unreal-editor', label: 'Unreal: Open in Unreal Editor', icon: 'link-external', when: open, run: () => launch() },
      { id: 'unreal-play', label: 'Unreal: Play Standalone', icon: 'play', when: game, run: () => launch(true) },
      { id: 'unreal-attach', label: 'Unreal: Attach Debugger', icon: 'debug-alt', when: () => open() && !!a.debug, run: attachAny },
      { id: 'unreal-package', label: 'Unreal: Package Project…', icon: 'package', when: game, run: () => show('package') },
      { id: 'unreal-class', label: 'Unreal: New C++ Class…', icon: 'symbol-class', when: code, run: () => show('class') },
      { id: 'unreal-generate', label: 'Unreal: Generate Project Files', icon: 'sync', when: () => idle() && hasCode(), run: generate },
      { id: 'unreal-setup', label: 'Unreal: Set Up C/C++', icon: 'tools', when: () => idle() && hasCode(), run: setUp },
      { id: 'unreal-log', label: 'Unreal: Show Log', icon: 'output', when: open, run: () => show('log') },
      { id: 'unreal-stop', label: 'Unreal: Stop', icon: 'debug-stop', when: () => !!store.job, run: stop },
    ],
    reset: () => {
      store.project = null
      store.processes = null
      store.packaged = false
      clearProblems()
      clearLog()
    },
  })

  watch(
    () => a.ide.folder,
    async () => {
      try {
        await loadProject()
        await setUpNew()
      } catch (err) {
        fail('Unreal', err)
      }
    },
    { immediate: true },
  )
  // Settings closed: the engine's folder may be another.
  watch(
    () => a.ide.settingsOpen,
    (open) => {
      if (!open && store.project) void loadProject().catch((err) => fail('Unreal', err))
    },
  )
}
