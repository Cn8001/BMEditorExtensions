<script setup lang="ts">
import { computed } from 'vue'
import type { MenuItem } from '../bmext/bmeditor'
import { api, attachAny, generate, hasCode, launch, setUp, show, stop, store } from './api'

// The top bar's Unreal menu, beside the C/C++ extension's Run and Debug.
defineProps<{ compact?: number }>()

const DropMenu = api.components.DropMenu

const items = computed<MenuItem[]>(() => {
  const p = store.project!
  const code = hasCode()
  const engine = !!p.engine
  return [
    { id: 'h', heading: true, label: engine ? `${p.name} · Unreal ${p.version}` : `${p.name} · engine not found` },
    ...(engine ? [] : [{ id: 'settings', label: 'Set the Engine Folder…', icon: 'settings-gear' }]),
    { id: 'editor', label: 'Open in Unreal Editor', icon: 'link-external', disabled: !engine },
    ...(p.plugin ? [] : [{ id: 'play', label: 'Play Standalone', icon: 'play', disabled: !engine }]),
    { id: 'attach', label: 'Attach Debugger', detail: 'to the running editor or game', icon: 'debug-alt', disabled: !api.debug },
    { id: 's1', separator: true },
    ...(p.plugin ? [] : [{ id: 'package', label: 'Package Project…', icon: 'package' }]),
    { id: 'class', label: 'New C++ Class…', icon: 'symbol-class', disabled: !code || !engine },
    { id: 'log', label: 'Show Log', icon: 'output' },
    { id: 's2', separator: true },
    { id: 'generate', label: 'Generate Project Files', icon: 'sync', disabled: !code || !engine || !!store.job },
    { id: 'setup', label: 'Set Up C/C++', detail: 'IntelliSense and F5', icon: 'tools', disabled: !code || !engine || !!store.job },
  ]
})

const run: Record<string, () => unknown> = {
  settings: () => api.ui.openSettings(),
  editor: () => launch(),
  play: () => launch(true),
  attach: attachAny,
  package: () => show('package'),
  class: () => show('class'),
  log: () => show('log'),
  generate,
  setup: setUp,
}
</script>

<template>
  <div v-if="store.project" class="unreal">
    <button v-if="store.job" :title="store.job === 'package' ? 'Stop packaging' : 'Stop generating the project files'" @click="stop()">
      <i class="codicon codicon-debug-stop" /><span v-if="!compact">{{ store.job === 'package' ? 'Packaging…' : 'Generating…' }}</span>
    </button>
    <component :is="DropMenu" v-if="DropMenu" :items="items" align="right" :width="300" @select="(id: string) => run[id]?.()">
      <button title="Unreal Engine"><img :src="api.base + 'icon.svg'" alt="" /><span v-if="!compact">Unreal</span><i class="codicon codicon-chevron-down" /></button>
    </component>
  </div>
</template>

<style scoped>
.unreal {
  display: inline-flex;
  align-items: center;
}
button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border-radius: 4px;
  color: var(--text-dim);
  white-space: nowrap;
}
button:hover {
  background: var(--bg-hover);
  color: var(--text);
}
img {
  width: 16px;
  height: 16px;
}
</style>
