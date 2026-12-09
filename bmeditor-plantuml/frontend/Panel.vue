<script setup lang="ts">
import { computed } from 'vue'
import { api } from './api'
import Preview from './Preview.vue'

// The preview in the bottom panel, for an editor older than 0.1.12, which
// has no previews of extensions: the active tab's diagrams. The panel is
// there only while a PlantUML tab is active.

const tab = computed(() => {
  const t = api.ui.activeTab()
  return t?.language === 'plantuml' ? t : undefined
})
</script>

<template>
  <Preview v-if="tab" :key="tab.id" :tab="tab" />
</template>
