<script setup lang="ts">
import { onBeforeUnmount } from 'vue'
import type { Tab } from '../bmext/bmeditor'
import { follow } from './follow'
import Diagrams from './Diagrams.vue'

// The editor's preview of a PlantUML tab (BMEditor 0.1.12), beside or in
// place of its text.

const props = defineProps<{ tab: Tab }>()
const { drawing, stop } = follow(() => props.tab)
onBeforeUnmount(stop)
</script>

<template>
  <Diagrams :drawing="drawing" />
</template>
