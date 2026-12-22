<script setup lang="ts">
import { computed, type Component } from 'vue'
import { store, type Tab } from './api'
import AttachTab from './AttachTab.vue'
import ClassTab from './ClassTab.vue'
import LogTab from './LogTab.vue'
import PackageTab from './PackageTab.vue'

const tabs: { id: Tab; label: string; icon: string; view: Component }[] = [
  { id: 'package', label: 'Package', icon: 'package', view: PackageTab },
  { id: 'attach', label: 'Attach', icon: 'debug-alt', view: AttachTab },
  { id: 'class', label: 'New Class', icon: 'symbol-class', view: ClassTab },
  { id: 'log', label: 'Log', icon: 'output', view: LogTab },
]
// A plugin is packaged in a project that uses it.
const shown = computed(() => tabs.filter((t) => t.id !== 'package' || !store.project?.plugin))
const current = computed(() => shown.value.find((t) => t.id === store.tab) ?? shown.value[0])
</script>

<template>
  <div class="unreal-panel">
    <p v-if="!store.project" class="empty">Open the folder of a .uproject or .uplugin.</p>
    <template v-else>
      <nav>
        <button v-for="t in shown" :key="t.id" type="button" :class="{ on: current.id === t.id }" @click="store.tab = t.id"><i class="codicon" :class="'codicon-' + t.icon" />{{ t.label }}</button>
      </nav>
      <component :is="current.view" class="tab" />
    </template>
  </div>
</template>

<style>
.unreal-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  font-size: 12px;
}
.unreal-panel nav {
  display: flex;
  gap: 2px;
  padding: 4px 8px;
  border-bottom: 1px solid var(--border);
}
.unreal-panel button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 4px;
  color: var(--text-dim);
}
.unreal-panel button:hover:not(:disabled) {
  background: var(--bg-hover);
  color: var(--text);
}
.unreal-panel button:disabled {
  opacity: 0.5;
}
.unreal-panel button.on {
  background: var(--bg-active);
  color: var(--accent);
}
.unreal-panel button.primary {
  border: 1px solid var(--accent);
  color: var(--accent);
}
.unreal-panel .tab {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.unreal-panel .empty {
  padding: 12px;
  color: var(--text-dim);
}
.unreal-panel form {
  padding: 10px 12px;
}
.unreal-panel .fields {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 10px 14px;
  max-width: 980px;
}
.unreal-panel .fields label {
  display: flex;
  flex-direction: column;
  gap: 4px;
  color: var(--text-dim);
}
.unreal-panel .checks {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
  margin: 12px 0;
}
.unreal-panel .checks label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.unreal-panel .go {
  display: flex;
  align-items: center;
  gap: 8px;
}
.unreal-panel small {
  color: var(--text-faint);
}
</style>
