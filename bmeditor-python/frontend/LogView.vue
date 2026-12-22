<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import { open, places, type Log } from './api'

// A log that stays at its end while the user has not scrolled up.
const props = defineProps<{ log: Log }>()
const el = ref<HTMLElement>()
let atEnd = true

function scrolled() {
  if (el.value) atEnd = el.value.scrollHeight - el.value.scrollTop - el.value.clientHeight < 30
}
async function follow() {
  if (!atEnd) return
  await nextTick()
  if (el.value) el.value.scrollTop = el.value.scrollHeight
}
watch(props.log.lines, follow)
onMounted(follow)
</script>

<template>
  <div ref="el" class="log" @scroll="scrolled">
    <div v-for="l in log.lines" :key="l.id" :class="l.stream"><template v-for="(p, i) in places(l.text)" :key="i"><a v-if="p.file" @click="open(p.file, p.line)">{{ p.text }}</a><template v-else>{{ p.text }}</template></template></div>
  </div>
</template>
