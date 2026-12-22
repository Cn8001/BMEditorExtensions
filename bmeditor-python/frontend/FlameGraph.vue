<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { open, relative } from './api'
import { isLibrary, layout, percent, type Block, type Profile } from './profile'

// The flame graph: callers above, what they called below, as wide as the
// time in it. A click opens the function; a double click widens it.
const props = defineProps<{ profile: Profile }>()

const ROW = 19
const canvas = ref<HTMLCanvasElement>()
const box = ref<HTMLElement>()
const width = ref(600)
const zoom = ref<Block | null>(null)
const hover = ref<{ block: Block; x: number; y: number } | null>(null)
const graph = computed(() => layout(props.profile))
const range = computed(() => (zoom.value ? { from: zoom.value.from, size: zoom.value.size } : { from: 0, size: Math.max(1, graph.value.total) }))
const frame = (b: Block) => props.profile.frames![b.frame]

function place(b: Block) {
  const { from, size } = range.value
  const x = Math.max(0, ((b.from - from) / size) * width.value)
  const end = Math.min(width.value, ((b.from + b.size - from) / size) * width.value)
  return { x, w: end - x }
}

function draw() {
  const el = canvas.value
  const c = el?.getContext('2d')
  if (!el || !c) return
  const ratio = window.devicePixelRatio || 1
  el.width = width.value * ratio
  el.height = graph.value.depth * ROW * ratio
  c.scale(ratio, ratio)
  c.font = '11px ' + (getComputedStyle(el).getPropertyValue('--font-ui') || 'sans-serif')
  c.textBaseline = 'middle'
  for (const b of graph.value.blocks) {
    const { x, w } = place(b)
    if (w < 0.5) continue
    const y = b.depth * ROW
    c.globalAlpha = zoom.value && b.depth < zoom.value.depth ? 0.45 : hover.value?.block === b ? 0.8 : 1
    c.fillStyle = isLibrary(frame(b)[1]) ? '#2f86b8' : '#c07a2c'
    c.fillRect(x, y, Math.max(0.5, w - 1), ROW - 1)
    if (w < 28) continue
    c.globalAlpha = 1
    c.fillStyle = '#171614'
    const name = frame(b)[0]
    const fits = Math.floor((w - 8) / 6)
    c.fillText(name.length > fits ? name.slice(0, Math.max(1, fits - 1)) + '…' : name, x + 4, y + ROW / 2)
  }
}

function at(e: MouseEvent): Block | null {
  const r = canvas.value!.getBoundingClientRect()
  const x = e.clientX - r.left
  const depth = Math.floor((e.clientY - r.top) / ROW)
  return graph.value.blocks.find((b) => {
    if (b.depth !== depth) return false
    const p = place(b)
    return p.w >= 0.5 && x >= p.x && x < p.x + p.w
  }) ?? null
}
function move(e: MouseEvent) {
  const b = at(e)
  const r = box.value!.getBoundingClientRect()
  hover.value = b ? { block: b, x: Math.min(e.clientX - r.left + 12, Math.max(0, r.width - 330)), y: e.clientY - r.top + 14 } : null
}
let click = 0
function pick(e: MouseEvent) {
  const b = at(e)
  window.clearTimeout(click)
  if (!b) return
  const [, file, line] = frame(b)
  click = window.setTimeout(() => open(file, line), 250)
}
function widen(e: MouseEvent) {
  window.clearTimeout(click)
  zoom.value = at(e)
}

let watcher: ResizeObserver | undefined
onMounted(() => {
  watcher = new ResizeObserver(() => (width.value = Math.max(50, box.value?.clientWidth ?? 600)))
  watcher.observe(box.value!)
  draw()
})
onBeforeUnmount(() => {
  watcher?.disconnect()
  window.clearTimeout(click)
})
watch(() => props.profile, () => ((zoom.value = null), (hover.value = null)))
watch([graph, width, zoom, () => hover.value?.block], draw, { flush: 'post' })
</script>

<template>
  <div class="flame">
    <div class="key">
      <span><i class="mine" />Your code</span><span><i class="library" />Python and packages</span>
      <span class="dim">Click opens a function, double click widens it.</span>
      <button v-if="zoom" @click="zoom = null"><i class="codicon codicon-screen-full" />Show all</button>
    </div>
    <div class="area">
      <div ref="box" class="scroller">
        <canvas ref="canvas" role="img" aria-label="Flame graph; the Functions view has the same as a table" :style="{ width: width + 'px', height: graph.depth * ROW + 'px' }" @mousemove="move" @mouseleave="hover = null" @click="pick" @dblclick="widen" />
      </div>
      <div v-if="hover" class="tip" :style="{ left: hover.x + 'px', top: hover.y + 'px' }">
        <b>{{ frame(hover.block)[0] }}</b>
        <span>{{ percent(hover.block.size, graph.total) }}, {{ hover.block.size }} samples</span>
        <span class="dim">{{ relative(frame(hover.block)[1]) }}:{{ frame(hover.block)[2] }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.bmx-python .flame { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.bmx-python .key { display: flex; flex: none; align-items: center; gap: 14px; min-height: 26px; padding: 2px 10px; color: var(--text-dim); }
.bmx-python .key span i { display: inline-block; width: 9px; height: 9px; margin-right: 5px; border-radius: 2px; }
.bmx-python .key .mine { background: #c07a2c; }
.bmx-python .key .library { background: #2f86b8; }
.bmx-python .area { position: relative; flex: 1; min-height: 0; overflow: hidden; }
.bmx-python .scroller { height: 100%; overflow: hidden auto; }
.bmx-python canvas { display: block; cursor: pointer; }
.bmx-python .tip { position: absolute; z-index: 5; display: grid; gap: 2px; width: max-content; max-width: 320px; padding: 6px 9px; pointer-events: none; overflow-wrap: anywhere; background: var(--bg-raised); border: 1px solid var(--border-strong); border-radius: 5px; }
</style>
