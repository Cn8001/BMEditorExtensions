<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { api, type Drawing } from './api'

// A drawing's diagrams, one under another. Each is shown through an img,
// so an SVG runs no script and loads nothing. A click switches between
// fitting the width and each diagram's own size.

const props = defineProps<{ drawing: Drawing; hint?: string }>()
const urls = ref<string[]>([])
const actual = ref(false)

watch(
  () => props.drawing.diagrams,
  (diagrams) => {
    for (const u of urls.value) URL.revokeObjectURL(u)
    urls.value = diagrams.map((d) => URL.createObjectURL(new Blob([d.svg], { type: 'image/svg+xml' })))
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  for (const u of urls.value) URL.revokeObjectURL(u)
})
</script>

<template>
  <div class="puml-preview">
    <div v-if="drawing.failure" class="puml-failure">
      <span>{{ drawing.failure }}</span>
      <button title="PlantUML's settings" @click="api.ui.openSettings()"><i class="codicon codicon-gear" /></button>
    </div>
    <div class="puml-stage" :class="{ actual }" :title="actual ? 'Click to fit' : 'Click for actual size'" @click="actual = !actual">
      <img v-for="(u, i) in urls" :key="u" :src="u" :alt="`${drawing.name}, diagram ${i + 1}`" draggable="false" />
      <p v-if="!urls.length && !drawing.failure" class="puml-empty">{{ drawing.busy ? 'Drawing…' : hint || 'No diagram.' }}</p>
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
<style>
.puml-modes {
  position: absolute;
  top: 8px;
  right: 18px;
  z-index: 4;
  display: flex;
  padding: 3px;
  border-radius: 7px;
  background: var(--bg-raised);
  border: 1px solid var(--border-strong);
}
.puml-modes[hidden] {
  display: none;
}
</style>
