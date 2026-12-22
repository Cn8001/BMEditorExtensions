<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { clearLog, followLog, lines, path } from './log'

const level = ref<'log' | 'warning' | 'error'>('log')
const filter = ref('')
const box = ref<HTMLElement>()

const shown = computed(() => {
  const f = filter.value.trim().toLowerCase()
  return lines.value.filter((l) => (level.value === 'log' || l.level === 'error' || l.level === level.value) && (!f || l.text.toLowerCase().includes(f)))
})

// The end stays in view, unless the user scrolled up to read.
let atEnd = true
function onScroll() {
  const el = box.value!
  atEnd = el.scrollTop + el.clientHeight >= el.scrollHeight - 30
}
async function toEnd() {
  if (!atEnd) return
  await nextTick()
  if (box.value) box.value.scrollTop = box.value.scrollHeight
}
watch(shown, toEnd)
onMounted(() => {
  void followLog()
  void toEnd()
})
</script>

<template>
  <div class="log">
    <div class="go bar">
      <select v-model="level"><option value="log">Everything</option><option value="warning">Warnings and errors</option><option value="error">Errors</option></select>
      <input v-model="filter" placeholder="Filter, e.g. LogTemp" spellcheck="false" />
      <button type="button" title="Clear" @click="clearLog()"><i class="codicon codicon-clear-all" /></button>
      <small>{{ path }}</small>
    </div>
    <div ref="box" class="lines" @scroll="onScroll">
      <p v-if="!lines.length" class="empty">Nothing yet: the log comes as the Unreal Editor or the game runs.</p>
      <div v-for="l in shown" :key="l.id" :class="l.level">{{ l.text }}</div>
    </div>
  </div>
</template>

<style scoped>
.log {
  display: flex;
  flex-direction: column;
  overflow: hidden !important;
}
.bar {
  flex: none;
  padding: 5px 12px;
}
.lines {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 4px 12px;
  font-family: var(--font-mono, monospace);
  white-space: pre-wrap;
  word-break: break-word;
}
.lines > div {
  content-visibility: auto;
  contain-intrinsic-size: auto 17px;
}
.error {
  color: var(--error);
}
.warning {
  color: var(--warning);
}
</style>
