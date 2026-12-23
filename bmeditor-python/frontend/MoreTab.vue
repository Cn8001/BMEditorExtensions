<script setup lang="ts">
import { computed } from 'vue'
import { api, dock, openWindow, store } from './api'
import { attachPort, idle, profile, setLevel } from './jobs'

// What most programs never need, each with a line that says what it is
// for. A page of the panel, not a menu, so nothing lies over the editor.
interface Row {
  icon: string
  label: string
  text: string
  run: () => unknown
  runs?: boolean // starts a program: not while one runs
}

const rows = computed<Row[]>(() => [
  { icon: 'settings', label: 'Run options', text: 'Arguments, environment variables, another folder', run: () => (store.view = 'configurations') },
  { icon: 'vm', label: 'Python versions', text: 'Use another Python, or make a new environment', run: () => (store.view = 'environments') },
  { icon: 'flame', label: 'Find slow code', text: 'Runs the program and shows where its time goes', run: () => profile('cpu'), runs: true },
  { icon: 'graph', label: 'Find memory use', text: 'Runs the program and shows the lines that hold the most', run: () => profile('mem'), runs: true },
  { icon: 'server-process', label: 'Programs already running', text: 'Measure or debug one, or open a saved profile', run: () => (store.view = 'profile') },
  { icon: 'plug', label: 'Connect to a debugger', text: 'A program that waits with debugpy, at host:port', run: attachPort, runs: true },
  ...(api.ui.inPopup
    ? [{ icon: 'layout-panel', label: 'Back to the editor', text: 'Close this window and show the panel at the bottom', run: dock }]
    : api.ui.openPopup
      ? [{ icon: 'link-external', label: 'Open in a window', text: 'Move this panel out, to another screen for example', run: openWindow }]
      : []),
])
</script>

<template>
  <div class="scroll">
    <div class="bar">
      <label title="How much the editor reports in this project's code">Warnings in this project
        <select :value="store.project!.level ?? ''" @change="setLevel(($event.target as HTMLSelectElement).value)">
          <option value="">As in Settings</option>
          <option value="off">Off</option>
          <option value="basic">Basic</option>
          <option value="standard">Standard</option>
          <option value="strict">Strict</option>
        </select>
      </label>
    </div>
    <div class="tiles">
      <button v-for="r in rows" :key="r.label" class="tile" :disabled="r.runs && !idle()" @click="r.run()">
        <i class="codicon" :class="'codicon-' + r.icon" />
        <span><b>{{ r.label }}</b><small>{{ r.text }}</small></span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.bmx-python label { display: inline-flex; align-items: center; gap: 8px; color: var(--text-dim); }
.bmx-python .tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 6px; padding: 10px; }
.bmx-python .tile { align-items: flex-start; gap: 10px; padding: 8px 10px; text-align: left; white-space: normal; border: 1px solid var(--border); }
.bmx-python .tile .codicon { font-size: 16px; color: var(--accent); }
.bmx-python .tile b { display: block; font-weight: 500; color: var(--text); }
.bmx-python .tile small { font-size: 11px; color: var(--text-faint); }
</style>
