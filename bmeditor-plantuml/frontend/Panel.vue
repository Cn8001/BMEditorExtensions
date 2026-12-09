<script setup lang="ts">
import { onBeforeUnmount } from 'vue'
import { api } from './api'
import { follow } from './follow'
import Diagrams from './Diagrams.vue'

// The diagrams in the bottom panel: the active tab's. The panel is there
// only while a PlantUML tab is active.

const { drawing, stop } = follow(() => {
  const t = api.ui.activeTab()
  return t?.language === 'plantuml' ? t : undefined
})
onBeforeUnmount(stop)
</script>

<template>
  <Diagrams :drawing="drawing" />
</template>
