<script setup lang="ts">
import { onMounted } from 'vue'
import { attach, listProcesses, store } from './api'

onMounted(() => {
  if (!store.processes && !store.listing) void listProcesses()
})
</script>

<template>
  <div>
    <div class="go bar">
      <button type="button" @click="listProcesses()"><i class="codicon codicon-refresh" :class="{ 'codicon-modifier-spin': store.listing }" />Refresh</button>
      <small>With the C/C++ extension's debugger.</small>
    </div>
    <p v-if="store.processes && !store.processes.length" class="empty">No Unreal Editor and no build of this game is running.</p>
    <div v-for="p in store.processes ?? []" :key="p.pid" class="process" :title="p.args || p.path">
      <button type="button" class="primary" @click="attach(p)"><i class="codicon codicon-debug-alt" />Attach</button>
      <b>{{ p.name }}</b><small>{{ p.pid }}</small>
      <span class="what">{{ p.ours ? 'this project' : 'another project' }}</span>
      <small class="args">{{ p.args }}</small>
    </div>
  </div>
</template>

<style scoped>
.bar {
  padding: 6px 12px;
}
.process {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 4px 12px;
}
.what {
  flex: none;
  color: var(--text-dim);
}
.args {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
