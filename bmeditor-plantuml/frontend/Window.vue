<script setup lang="ts">
import { onBeforeUnmount, reactive } from 'vue'
import { api, emptyDrawing, type Drawing } from './api'
import Diagrams from './Diagrams.vue'

// The diagrams in a window of their own. The window has no text of the
// main window's tabs: the main window draws the active PlantUML tab and
// the backend passes each drawing on to here.

const drawing = reactive(emptyDrawing())
const take = (d: Drawing | null) => d && Object.assign(drawing, d)
void api.call<Drawing | null>('last').then(take)
const off = api.on('drawing', take)
onBeforeUnmount(off)
</script>

<template>
  <div class="puml-window">
    <div class="puml-title">{{ drawing.name || 'PlantUML' }}</div>
    <Diagrams :drawing="drawing" hint="Open a PlantUML file in the editor." />
  </div>
</template>

<style>
.puml-window {
  display: flex;
  flex-direction: column;
  height: 100vh;
}
.puml-title {
  flex: none;
  padding: 6px 12px;
  border-bottom: 1px solid var(--border);
  background: var(--bg-side);
  color: var(--text-dim);
  font-family: var(--font-ui);
  font-size: 12px;
}
.puml-window .puml-preview {
  flex: 1;
  height: auto;
}
.puml-window .puml-stage {
  padding-top: 16px;
}
</style>
