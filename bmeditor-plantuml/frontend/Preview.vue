<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import type { Tab } from '../bmext/bmeditor'
import { api, type Diagram } from './api'

// A file's diagrams, drawn by the backend and kept up as the file is
// edited. Each is shown through an img, so an SVG runs no script and
// loads nothing. A diagram PlantUML cannot read is drawn as its error, and
// the error goes to Problems on its line.

const props = defineProps<{ tab: Tab }>()
const urls = ref<string[]>([])
const failure = ref('')
const busy = ref(false)
const actual = ref(false) // each diagram at its own size, else fitted to the width
let timer = 0
let pending: ReturnType<typeof api.call> | null = null

function show(diagrams: Diagram[]) {
  for (const u of urls.value) URL.revokeObjectURL(u)
  urls.value = diagrams.map((d) => URL.createObjectURL(new Blob([d.svg], { type: 'image/svg+xml' })))
  api.ui.setProblems(
    `plantuml:${props.tab.path}`,
    diagrams.filter((d) => d.error).map((d) => ({ file: props.tab.path, line: d.line + 1, col: 1, severity: 'error' as const, message: d.error!, source: 'PlantUML' })),
  )
}

async function render() {
  pending?.cancel()
  const call = api.call<Diagram[]>('render', { text: api.session.textOf(props.tab.id), path: props.tab.path })
  pending = call
  busy.value = true
  try {
    const diagrams = await call
    if (pending !== call) return
    failure.value = ''
    show(diagrams)
  } catch (err) {
    // The last good drawing stays, under what went wrong.
    if (pending === call) failure.value = api.ui.failureOf(err).message
  } finally {
    if (pending === call) busy.value = false
  }
}

watch(
  () => [props.tab.id, props.tab.version] as const,
  (now, old) => {
    window.clearTimeout(timer)
    if (!old || old[0] !== now[0]) {
      if (old) api.ui.setProblems(`plantuml:${api.session.tab(old[0])?.path ?? ''}`, [])
      void render()
    } else timer = window.setTimeout(render, 500)
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.clearTimeout(timer)
  pending?.cancel()
  for (const u of urls.value) URL.revokeObjectURL(u)
  api.ui.setProblems(`plantuml:${props.tab.path}`, [])
})
</script>

<template>
  <div class="puml-preview">
    <div v-if="failure" class="puml-failure">
      <span>{{ failure }}</span>
      <button title="PlantUML's settings" @click="api.ui.openSettings()"><i class="codicon codicon-gear" /></button>
    </div>
    <div class="puml-stage" :class="{ actual }" :title="actual ? 'Click to fit' : 'Click for actual size'" @click="actual = !actual">
      <img v-for="(u, i) in urls" :key="u" :src="u" :alt="`${tab.name}, diagram ${i + 1}`" draggable="false" />
      <p v-if="!urls.length && !failure" class="puml-empty">{{ busy ? 'Drawing…' : 'No diagram.' }}</p>
    </div>
  </div>
</template>

<style>
.puml-preview {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  height: 100%;
  background: #fff;
}
.puml-failure {
  flex: none;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  background: rgba(229, 115, 111, 0.12);
  border-bottom: 1px solid var(--error);
  color: #7a2622;
  font-family: var(--font-mono);
  font-size: 12px;
  white-space: pre-wrap;
}
.puml-failure span {
  flex: 1;
}
.puml-failure button {
  border: 0;
  background: none;
  color: inherit;
  cursor: pointer;
}
.puml-stage {
  flex: 1;
  overflow: auto;
  padding: 40px 16px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 24px;
  cursor: zoom-in;
}
.puml-stage img {
  max-width: 100%;
  flex: none;
}
.puml-stage.actual {
  align-items: flex-start;
  cursor: zoom-out;
}
.puml-stage.actual img {
  max-width: none;
}
.puml-empty {
  color: #888;
  font-family: var(--font-ui);
  font-size: 12px;
}
</style>
