<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, triggerRef, watch } from 'vue'
import { api, label, loadWorkspace, openPath, regenerate, setConfiguration, setStartup, store, type Configuration, type Item } from './api'
import { debug, start } from './jobs'
import Properties from './Properties.vue'
import { expandable, openDeferred, pathTo, solutionTree, walk, type Node, type Row } from './tree'

// The Solution Explorer, as Visual Studio has it beside the files: the
// configuration, the solution's folders, projects and filters, the startup
// project in bold, and the selected project's properties under it.

const open = reactive(new Set<string>())
const filter = ref('')
const selected = ref('')
const treeEl = ref<HTMLElement>()
const rootEl = ref<HTMLElement>()
const track = ref(true)

const tree = computed(() => (store.workspace ? solutionTree(store.workspace) : null))
const configurations = computed(() => store.workspace?.configurations ?? [])
const active = computed(() => (store.workspace ? label(store.workspace.active) : ''))

function pick(e: Event) {
  const value = (e.target as HTMLSelectElement).value
  const c = configurations.value.find((x: Configuration) => label(x) === value)
  if (c && value !== active.value) void setConfiguration(c)
}

// The filter applies after a pause in typing.
const filtering = ref('')
let filterTimer = 0
watch(filter, (f) => {
  window.clearTimeout(filterTimer)
  filterTimer = window.setTimeout(() => (filtering.value = f), f ? 150 : 0)
})

// Rows are made a page at a time as the list scrolls, and only those on
// screen are drawn.
const PAGE = 400
const ROW = 22
const scrollTop = ref(0)
const viewHeight = ref(600)
const loaded = shallowRef<Row[]>([])
const done = ref(true)
let rowsLeft: Generator<Row> | null = null

function pull(n: number) {
  if (!rowsLeft) return
  for (let i = 0; i < n; i++) {
    const r = rowsLeft.next()
    if (r.done) {
      done.value = true
      rowsLeft = null
      break
    }
    loaded.value.push(r.value)
  }
  triggerRef(loaded)
}

function restart(keep = 0) {
  rowsLeft = tree.value ? walk(tree.value, open, filtering.value) : null
  loaded.value = []
  done.value = !rowsLeft
  pull(Math.max(PAGE, keep))
  if (!keep && treeEl.value) {
    treeEl.value.scrollTop = 0
    scrollTop.value = 0
  }
}
watch([tree, filtering], () => restart(), { immediate: true })
watch(
  () => open.size,
  () => {
    if (!filtering.value.trim()) restart(loaded.value.length)
  },
)

const range = computed(() => {
  const from = Math.min(loaded.value.length, Math.max(0, Math.floor(scrollTop.value / ROW) - 10))
  const to = Math.min(loaded.value.length, Math.ceil((scrollTop.value + viewHeight.value) / ROW) + 10)
  return { from, to }
})
const shown = computed(() => loaded.value.slice(range.value.from, range.value.to))

function onScroll() {
  scrollTop.value = treeEl.value?.scrollTop ?? 0
  if (!done.value && range.value.to >= loaded.value.length - 10) pull(PAGE)
}

let resize: ResizeObserver | undefined
watch(treeEl, (el) => {
  resize?.disconnect()
  if (!el || typeof ResizeObserver === 'undefined') return
  const measure = () => (viewHeight.value = el.clientHeight || 600)
  measure()
  resize = new ResizeObserver(measure)
  resize.observe(el)
})

function scrollToRow(id: string) {
  let i = loaded.value.findIndex((r) => r.node.id === id)
  while (i < 0 && !done.value) {
    const from = loaded.value.length
    pull(PAGE)
    i = loaded.value.findIndex((r, k) => k >= from && r.node.id === id)
  }
  const el = treeEl.value
  if (i < 0 || !el) return
  const y = i * ROW
  if (y < el.scrollTop) el.scrollTop = y
  else if (y + ROW > el.scrollTop + el.clientHeight) el.scrollTop = y + ROW - el.clientHeight
  onScroll()
}

// A new workspace opens on its folders and projects.
watch(
  tree,
  (t) => {
    if (!t) return
    open.add(t.id)
    for (const c of t.children ?? []) if (c.kind === 'folder') open.add(c.id)
  },
  { immediate: true },
)

function collapseAll() {
  open.clear()
  if (tree.value) open.add(tree.value.id)
}

// reveal opens the nodes above the active tab's file and selects it, as
// Track Active Item does.
async function reveal() {
  const t = tree.value
  const tab = api.ide.activeId ? api.session.tab(api.ide.activeId) : undefined
  if (!track.value || !t || !tab?.path) return
  const ids = pathTo(t, tab.path)
  if (!ids) return
  for (const id of ids.slice(0, -1)) open.add(id)
  selected.value = ids[ids.length - 1]
  await nextTick()
  scrollToRow(selected.value)
}
watch(() => [api.ide.activeId, tree.value, track.value], () => void reveal(), { immediate: true })

function startup(n: Node): boolean {
  return n.kind === 'project' && !!n.target && n.target === store.workspace?.startup
}

function runnable(n: Node): boolean {
  return !!n.target && !!store.workspace?.targets?.some((t) => t.id === n.target && t.runnable)
}

function select(n: Node) {
  selected.value = n.id
  store.ui.selected = n.kind === 'project' ? { kind: 'project', name: n.label, path: n.path, project: n.project } : null
}

function click(n: Node) {
  select(n)
  if (expandable(n)) {
    if (open.has(n.id)) open.delete(n.id)
    else {
      open.add(n.id)
      if (n.deferred) void openDeferred(n, () => api.call<{ items: Item[] }>('projectItems', { path: n.path }).then((r) => r.items ?? []), () => restart(loaded.value.length))
    }
  } else if (n.path && (n.kind === 'file' || n.kind === 'error')) {
    void openPath(n.path)
  }
}

// The context menu, inside the view: never over the editor's own menus.
interface MenuEntry {
  label: string
  icon: string
  run: () => unknown
  enabled?: boolean
}

const menu = ref<{ node: Node; x: number; y: number } | null>(null)
const busy = () => !!store.job || store.debugging

function entries(n: Node): MenuEntry[] {
  const out: MenuEntry[] = []
  if (n.kind === 'file' && n.path) out.push({ label: 'Open', icon: 'go-to-file', run: () => openPath(n.path!) })
  if (n.kind === 'solution') {
    const what = store.workspace?.system === 'msbuild' ? 'Solution' : ''
    out.push({ label: `Build ${what}`.trim(), icon: 'package', run: () => start('build'), enabled: !busy() })
    out.push({ label: `Rebuild ${what}`.trim(), icon: 'refresh', run: () => start('rebuild'), enabled: !busy() })
    out.push({ label: `Clean ${what}`.trim(), icon: 'trash', run: () => start('clean'), enabled: !busy() })
    if (store.workspace?.system === 'cmake') out.push({ label: 'Configure', icon: 'gear', run: () => start('configure'), enabled: !busy() })
    out.push({ label: 'Regenerate IntelliSense', icon: 'sync', run: regenerate, enabled: !busy() })
  }
  if (n.kind === 'project' && n.target) {
    out.push({ label: 'Build', icon: 'package', run: () => start('build', n.target), enabled: !busy() })
    out.push({ label: 'Rebuild', icon: 'refresh', run: () => start('rebuild', n.target), enabled: !busy() })
    out.push({ label: 'Clean', icon: 'trash', run: () => start('clean', n.target), enabled: !busy() })
    if (runnable(n)) {
      out.push({ label: 'Set as Startup Project', icon: 'star-full', run: () => setStartup(n.target!), enabled: !startup(n) })
      out.push({ label: 'Run', icon: 'play', run: () => start('run', n.target), enabled: !busy() })
      out.push({ label: 'Debug', icon: 'debug-alt', run: () => debug(n.target), enabled: !busy() && !!api.debug })
    }
  }
  if ((n.kind === 'project' || n.kind === 'solution') && n.path && /\.(sln|vcxproj|txt|json)$|Makefile$/i.test(n.path)) {
    out.push({ label: n.kind === 'project' ? 'Open Project File' : 'Open Solution File', icon: 'file-code', run: () => openPath(n.path!) })
  }
  if (n.path) out.push({ label: 'Copy Path', icon: 'copy', run: () => navigator.clipboard?.writeText(n.path!) })
  if (n.kind === 'solution') out.push({ label: 'Collapse All', icon: 'collapse-all', run: collapseAll })
  return out
}

function openMenu(n: Node, e: MouseEvent) {
  select(n)
  if (!entries(n).length || !rootEl.value) return
  const box = rootEl.value.getBoundingClientRect()
  const x = Math.max(0, Math.min(e.clientX - box.left, box.width - 200))
  const y = Math.max(0, Math.min(e.clientY - box.top, box.height - 220))
  menu.value = { node: n, x, y }
}

function choose(entry: MenuEntry) {
  menu.value = null
  if (entry.enabled !== false) void entry.run()
}

function closeMenu() {
  menu.value = null
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && menu.value) {
    menu.value = null
    e.stopPropagation()
  }
}
onMounted(() => {
  window.addEventListener('click', closeMenu)
  window.addEventListener('blur', closeMenu)
  window.addEventListener('keydown', onKey, true)
})
onBeforeUnmount(() => {
  resize?.disconnect()
  window.removeEventListener('click', closeMenu)
  window.removeEventListener('blur', closeMenu)
  window.removeEventListener('keydown', onKey, true)
})

defineExpose({ entries, menu, open, rows: loaded })
</script>

<template>
  <div ref="rootEl" class="bmx-c bmx-c-explorer">
    <div class="bar">
      <select v-if="configurations.length > 1" class="config" :value="active" title="Configuration" :disabled="!!store.job" @change="pick">
        <option v-for="c in configurations" :key="label(c)" :value="label(c)">{{ label(c) }}</option>
      </select>
      <input v-model="filter" class="filter" placeholder="Search Solution Explorer" spellcheck="false" />
      <span class="tools">
        <button title="Track Active Item" :class="{ on: track }" @click="track = !track"><i class="codicon codicon-target" /></button>
        <button title="Collapse All" @click="collapseAll"><i class="codicon codicon-collapse-all" /></button>
        <button title="Refresh" @click="loadWorkspace(true)"><i class="codicon codicon-refresh" :class="{ 'codicon-modifier-spin': store.loading }" /></button>
      </span>
    </div>

    <div v-if="store.workspace?.state === 'unconfigured'" class="notice">
      <span>CMake has not configured {{ store.workspace.active.name }} yet: targets and IntelliSense come after it.</span>
      <button class="primary" :disabled="!!store.job" @click="start('configure')">Configure</button>
    </div>
    <div v-else-if="!store.clangd && store.workspace" class="notice">
      <span>clangd is not installed yet. BMEditor installs it when a C or C++ file opens; or set its path in Settings.</span>
      <button @click="api.ui.openSettings()">Settings</button>
    </div>

    <div ref="treeEl" class="tree" role="tree" @scroll="onScroll">
      <p v-if="!store.workspace" class="empty">{{ store.loading ? 'Reading the project…' : store.error || 'No C or C++ project here.' }}</p>
      <template v-else>
        <div :style="{ height: range.from * ROW + 'px' }" />
        <div
          v-for="r in shown"
          :key="r.node.id"
          class="row"
          role="treeitem"
          :aria-expanded="expandable(r.node) ? r.open : undefined"
          :class="[r.node.kind, { selected: selected === r.node.id, startup: startup(r.node) }]"
          :style="{ paddingLeft: 6 + r.depth * 14 + 'px' }"
          :title="r.node.title || r.node.path || r.node.label"
          @click="click(r.node)"
          @contextmenu.prevent.stop="openMenu(r.node, $event)"
        >
          <i class="chevron codicon" :class="expandable(r.node) ? (r.open ? 'codicon-chevron-down' : 'codicon-chevron-right') : ''" />
          <img v-if="r.node.image" class="icon" :src="api.base + r.node.image" alt="" />
          <i v-else class="codicon" :class="['codicon-' + r.node.icon, { 'codicon-modifier-spin': r.node.spin }]" />
          <span class="label">{{ r.node.label }}</span>
          <span v-if="r.node.detail" class="detail">{{ r.node.detail }}</span>
        </div>
        <div :style="{ height: (loaded.length - range.to) * ROW + 'px' }" />
      </template>
    </div>

    <Properties v-if="store.ui.selected?.project" :item="store.ui.selected" />

    <div v-if="menu" class="menu" role="menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @click.stop>
      <button v-for="e in entries(menu.node)" :key="e.label" role="menuitem" :disabled="e.enabled === false" @click="choose(e)">
        <i class="codicon" :class="'codicon-' + e.icon" />{{ e.label }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.bmx-c-explorer {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  min-width: 0;
  font-size: 12px;
}
.bmx-c-explorer .bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 2px;
  padding: 0 8px 6px;
}
/* A select is as wide as its longest option, and that width held the
   sidebar's row open: a long configuration pushed Refresh down. Its width
   is the row's; the option shows cut. */
.bmx-c-explorer .config {
  flex-basis: 100%;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  margin-bottom: 4px;
  text-overflow: ellipsis;
}
.bmx-c-explorer .filter {
  flex: 1;
  width: 0;
  min-width: 40px;
  margin-right: 4px;
}
/* The buttons keep together: in a narrow sidebar the search box shrinks
   first, and only then do they go to the next line, as one row on the right,
   rather than Refresh alone. */
.bmx-c-explorer .tools {
  display: flex;
  flex: none;
  gap: 2px;
  margin-left: auto;
}
.bmx-c-explorer button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 5px;
  border-radius: 4px;
  color: var(--text-dim);
}
.bmx-c-explorer button:hover:not(:disabled) {
  background: var(--bg-hover);
  color: var(--text);
}
.bmx-c-explorer button:disabled {
  opacity: 0.5;
}
.bmx-c-explorer .tools > button.on {
  background: var(--bg-active);
  color: var(--accent);
}
.bmx-c-explorer button.primary {
  background: var(--accent);
  color: var(--accent-ink, #000);
}
.bmx-c-explorer input,
.bmx-c-explorer select {
  background: var(--bg);
  color: var(--text);
  border: 1px solid var(--border-strong);
  border-radius: 4px;
  padding: 2px 6px;
  font: inherit;
}
.bmx-c-explorer .notice {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 8px 6px;
  padding: 6px 8px;
  border: 1px solid var(--border);
  border-radius: 4px;
  color: var(--text-dim);
  line-height: 1.4;
}
.bmx-c-explorer .tree {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 2px 0;
}
.bmx-c-explorer .row {
  display: flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding-right: 8px;
  cursor: pointer;
  white-space: nowrap;
  color: var(--text);
}
.bmx-c-explorer .row:hover {
  background: var(--bg-hover);
}
.bmx-c-explorer .row.selected {
  background: var(--bg-active);
}
.bmx-c-explorer .row.startup .label {
  font-weight: 700;
}
.bmx-c-explorer .row .chevron {
  width: 14px;
  color: var(--text-faint);
}
.bmx-c-explorer .row .codicon:not(.chevron) {
  color: var(--text-dim);
}
.bmx-c-explorer .row img.icon {
  width: 16px;
  height: 16px;
  flex: none;
}
.bmx-c-explorer .row.project .codicon:not(.chevron) {
  color: var(--accent);
}
.bmx-c-explorer .row.error .codicon:not(.chevron),
.bmx-c-explorer .row.error .detail {
  color: var(--warning, #d7a14a);
}
.bmx-c-explorer .label,
.bmx-c-explorer .detail {
  overflow: hidden;
  text-overflow: ellipsis;
}
.bmx-c-explorer .detail {
  color: var(--text-faint);
}
.bmx-c-explorer .empty {
  color: var(--text-dim);
  padding: 8px 12px;
  line-height: 1.5;
}
.bmx-c-explorer .menu {
  position: absolute;
  z-index: 39;
  display: flex;
  flex-direction: column;
  min-width: 190px;
  padding: 4px;
  background: var(--bg-raised);
  border: 1px solid var(--border-strong);
  border-radius: 7px;
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.5);
}
.bmx-c-explorer .menu button {
  gap: 8px;
  padding: 5px 9px;
  color: var(--text);
  text-align: left;
}
</style>
