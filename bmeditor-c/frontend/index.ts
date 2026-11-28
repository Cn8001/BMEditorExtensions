import type { ExtensionAPI } from '../bmext/bmeditor'
import { watch } from 'vue'
import { api, call, fail, loadWorkspace, setApi, store, type RunResult } from './api'
import { hasCFiles, cLanguage } from './languages'

// The editor calls this once, when it starts, with its API (bmext/bmeditor.d.ts).
export default function activate(editor: ExtensionAPI) {
  setApi(editor)
  const project = () => !!store.workspace && hasCFiles(store.workspace.entries)
  const build = async () => {
    store.building = true
    api.ui.showOutput()
    try {
      const result = await call<{ command: string; output: string }>('build')
      api.ui.output(`> ${result.command}`)
      if (result.output) api.ui.output(result.output)
      api.ui.toast('info', 'C build succeeded.', result.output || result.command)
    } catch (err) {
      fail('C build failed', err)
    } finally {
      store.building = false
    }
  }
  const run = async () => {
    store.running = true
    api.ui.showOutput()
    try {
      const result = await call<RunResult>('run')
      api.ui.output(`> ${result.build.command}`)
      if (result.build.output) api.ui.output(result.build.output)
      api.ui.output(`> ${result.command}`)
      if (result.output) api.ui.output(result.output)
      api.ui.toast('info', 'C program finished.', result.output || result.command)
    } catch (err) {
      fail('C run failed', err)
    } finally {
      store.running = false
    }
  }
  const stop = async () => {
    try {
      await call('stop')
    } catch (err) {
      fail('Stop C program', err)
    }
  }
  editor.register({
    languages: [cLanguage],
    project: {
      kind: 'c',
      label: 'C',
      logo: api.base + 'icon.svg',
      run: { label: 'Run', icon: 'play', title: 'Build and run C project', run, enabled: () => project() && !store.building && !store.running },
      build: { label: 'Build', icon: 'package', title: 'Build C project with configured compiler', run: build, enabled: () => project() && !store.building },
      stop: { run: stop, enabled: () => store.running },
    },
    commands: [
      {
        id: 'c-build',
        label: 'C: Build Project',
        icon: 'package',
        when: project,
        run: build,
      },
      {
        id: 'c-run',
        label: 'C: Run Project',
        icon: 'play',
        when: project,
        run,
      },
      {
        id: 'c-stop',
        label: 'C: Stop Program',
        icon: 'debug-stop',
        when: () => store.running,
        run: stop,
      },
    ],
    reset: () => {
      store.workspace = null
      store.error = ''
      store.building = false
      store.running = false
    },
  })
  watch(() => api.ide.folder, () => void loadWorkspace(), { immediate: true })
}
