<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, triggerRef, watch } from 'vue'
import { api, basename, call, fail, loadAssemblies, loadSolution, openPath, rel, sep, setShowGenerated, store } from './api'
import { canDelete, canDrop, canRename, move, nameOf, newFile, newFolder, placeOf, remove, rename, validName } from './fileops'
import { tail } from './paths'
import { inMain } from './remote'
import { expandable, packageCount, pathTo, solutionTree, walk, type Node, type Row } from './tree'
import Graph from './Graph.vue'

// The Solution Explorer: the solution as Visual Studio shows it, the
// assembly graph, New Script for a folder, and New File, New Folder,
// Rename, Delete and Move by drag and drop, as the editor's Explorer has
// them.

// side is the Explorer's Solution view: narrow, one row of tools, and the
// graph a view of its own.
const props = defineProps<{ side?: boolean }>()

const open = reactive(new Set<string>())
const filter = ref('')
const selected = ref('')
const treeEl = ref<HTMLElement>()

// Track Active Item and package projects, as Visual Studio's toolbar has
// them, kept between sessions.
const prefsKey = 'bmeditor-csharp.solution'
const prefs = reactive({ track: true, packages: false })
try {
  Object.assign(prefs, JSON.parse(localStorage.getItem(prefsKey) ?? '{}'))
} catch {
  // the defaults then
}
watch(prefs, () => {
  try {
    localStorage.setItem(prefsKey, JSON.stringify(prefs))
  } catch {
    // only for this session
  }
})

const tree = computed(() => (store.solution ? solutionTree(store.solution, sep(), prefs.packages) : null))
const packages = computed(() => (store.solution ? packageCount(store.solution) : 0))
// The filter applies after a pause in typing: in a large solution each
// text looks through every project's files.
const filtering = ref('')
let filterTimer = 0
watch(filter, (f) => {
  window.clearTimeout(filterTimer)
  filterTimer = window.setTimeout(() => (filtering.value = f), f ? 150 : 0)
})
// The rows are made a page at a time as the list scrolls, and only those
// on screen are drawn: a solution of any size, and a filter that matches
// most of it, shows every row without the wait.
const PAGE = 400
const ROW = 22
const scrollTop = ref(0)
const viewHeight = ref(window.innerHeight)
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

// restart makes the rows again, as many as were there, so a folder opened
// or closed keeps the list where it was.
function restart(keep = 0) {
  rowsLeft = tree.value ? walk(tree.value, open, filtering.value) : null
  loaded.value = []
  done.value = !rowsLeft
  pull(Math.max(PAGE, keep))
  // Other rows, such as a new filter's, start at the top.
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
watch(
  () => range.value.to >= loaded.value.length - 10,
  (near) => {
    if (near && !done.value) pull(PAGE)
  },
)
function onScroll() {
  scrollTop.value = treeEl.value?.scrollTop ?? 0
  if (!done.value && range.value.to >= loaded.value.length - 10) pull(PAGE)
}
let resize: ResizeObserver | undefined
watch(treeEl, (el) => {
  resize?.disconnect()
  if (!el) return
  const measure = () => (viewHeight.value = Math.min(el.clientHeight || window.innerHeight, window.innerHeight))
  measure()
  resize = new ResizeObserver(measure)
  resize.observe(el)
})
onBeforeUnmount(() => resize?.disconnect())

// scrollToRow brings a row into view, making rows up to it if need be.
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

// A new solution opens on its folders and projects.
watch(
  tree,
  (t) => {
    if (!t) return
    open.add(t.id)
    for (const c of t.children ?? []) if (c.kind === 'sfolder' && c.id !== 's:packages') open.add(c.id)
  },
  { immediate: true },
)

onMounted(() => {
  if (!store.solution && !store.busy.solution && store.workspace) void loadSolution()
  if (store.ui.solutionTab === 'graph' && !store.assemblies) void loadAssemblies()
})

watch(
  () => store.ui.solutionTab,
  (t) => t === 'graph' && !store.assemblies && loadAssemblies(),
)

watch(
  () => store.solutionPath,
  () => store.workspace && loadSolution(),
)

function collapseAll() {
  open.clear()
  if (tree.value) open.add(tree.value.id)
}

// reveal opens the folders above the active tab's file and selects it.
async function reveal() {
  const t = tree.value
  const tab = api.session.tab(api.ide.activeId)
  if (!prefs.track || !t || !tab?.path) return
  const ids = pathTo(t, tab.path)
  if (!ids) return
  for (const id of ids.slice(0, -1)) open.add(id)
  selected.value = ids[ids.length - 1]
  store.ui.selectedProject = null
  await nextTick()
  scrollToRow(selected.value)
}
watch(() => [api.ide.activeId, tree.value, prefs.track], () => void reveal(), { immediate: true })

// The context menu, and the bar that asks for a name or a yes.
const menu = ref<{ node: Node; x: number; y: number } | null>(null)
type Asking = 'file' | 'folder' | 'rename' | 'delete'
const asking = ref<{ kind: Asking; node: Node; value: string } | null>(null)
const askInput = ref<HTMLInputElement>()
const askError = computed(() => (asking.value && naming(asking.value.kind) && asking.value.value ? validName(asking.value.value) : ''))

interface MenuEntry {
  label: string
  icon: string
  run: () => unknown
  danger?: boolean
  checked?: boolean
  key?: string // its key, shown beside it
}

function entries(n: Node): MenuEntry[] {
  const out: MenuEntry[] = []
  const folder = n.dir
  if (n.kind === 'file' && n.path) out.push({ label: 'Open', icon: 'go-to-file', run: () => openPath(n.path!) })
  if (folder) {
    out.push({ label: 'New Script…', icon: 'new-file', run: () => (store.ui.newScriptDir = folder) })
    out.push({ label: 'New File…', icon: 'new-file', run: () => ask('file', n) })
    out.push({ label: 'New Folder…', icon: 'new-folder', run: () => ask('folder', n) })
  }
  if ((n.kind === 'project' || n.kind === 'solution') && n.path) out.push({ label: n.kind === 'project' ? 'Open Project File' : 'Open Solution File', icon: 'file-code', run: () => openPath(n.path!) })
  if (canRename(n)) out.push({ label: 'Rename…', icon: 'edit', key: 'F2', run: () => ask('rename', n) })
  if (canDelete(n)) out.push({ label: 'Delete', icon: 'trash', key: 'Del', danger: true, run: () => ask('delete', n) })
  const path = n.path ?? folder
  if (path) out.push({ label: 'Copy Path', icon: 'copy', run: () => navigator.clipboard?.writeText(path) })
  if (n.kind === 'solution') {
    out.push({ label: 'Collapse All', icon: 'collapse-all', run: collapseAll })
    if (store.workspace?.kind === 'unity') {
      out.push({ label: "Show Unity's Generated Files in Explorer", icon: 'eye', checked: store.showGenerated, run: () => inMain('setShowGenerated', !store.showGenerated) || setShowGenerated(!store.showGenerated) })
    }
  }
  return out
}

function openMenu(n: Node, e: MouseEvent) {
  selected.value = n.id
  store.ui.selectedProject = n.kind === 'project' ? (n.project ?? null) : null
  if (!entries(n).length) return
  menu.value = { node: n, x: Math.min(e.clientX, window.innerWidth - 260), y: Math.min(e.clientY, window.innerHeight - 260) }
}

function pick(entry: MenuEntry) {
  menu.value = null
  void entry.run()
}

function naming(kind: Asking): boolean {
  return kind !== 'delete'
}

function askText(a: { kind: Asking; node: Node }): string {
  const name = a.node.label
  switch (a.kind) {
    case 'file':
      return 'New file in ' + name
    case 'folder':
      return 'New folder in ' + name
    case 'rename':
      return api.ui.prompt && !api.ui.inPopup ? 'Rename ' + name : 'Rename ' + name + ' to'
  }
  const meta = store.workspace?.kind === 'unity' ? ', with its .meta' : ''
  return `Delete ${name}${a.node.kind === 'folder' ? ' and everything in it' : ''}${meta}?`
}

// ask asks in the editor's own box and question, as its Explorer does
// (BMEditor 0.2.0), else in the bar over the tree. A popup's window does
// not draw the editor's box.
async function ask(kind: Asking, node: Node) {
  const value = kind === 'rename' ? nameOf(node) : ''
  const ui = api.ui
  if (naming(kind) && ui.prompt && !ui.inPopup) {
    const placeholder = kind === 'folder' ? 'folder name' : kind === 'file' ? 'file name, e.g. README.md' : undefined
    let name = await ui.prompt({ title: askText({ kind, node }), placeholder, value })
    while (name !== null && name.trim() && validName(name.trim())) {
      ui.toast('error', validName(name.trim()))
      name = await ui.prompt({ title: askText({ kind, node }), placeholder, value: name })
    }
    if (name?.trim()) await act({ kind, node, value: name.trim() })
    return
  }
  if (!naming(kind) && ui.ask && !ui.inPopup) {
    const choice = await ui.ask({ title: askText({ kind, node }), message: [rel(placeOf(node)) || placeOf(node)], actions: [{ id: 'cancel', label: 'Cancel' }, { id: 'yes', label: 'Delete', primary: true }] })
    if (choice === 'yes') await act({ kind, node, value: '' })
    return
  }
  asking.value = { kind, node, value }
  await nextTick()
  const input = askInput.value
  if (!input) return
  input.focus()
  // The name without its extension selected, as Visual Studio does.
  const dot = value.lastIndexOf('.')
  input.setSelectionRange(0, kind === 'rename' && dot > 0 && node.kind === 'file' ? dot : value.length)
}

async function answer() {
  const a = asking.value
  if (!a) return
  const name = a.value.trim()
  if (naming(a.kind) && (!name || validName(name))) return
  asking.value = null
  await act({ ...a, value: name })
}

async function act(a: { kind: Asking; node: Node; value: string }) {
  const dir = a.node.dir
  if (a.kind === 'file' && dir) {
    open.add(a.node.id)
    await newFile(dir, a.value)
  } else if (a.kind === 'folder' && dir) {
    open.add(a.node.id)
    await newFolder(dir, a.value)
  } else if (a.kind === 'rename') {
    if (a.value !== nameOf(a.node)) await rename(a.node, a.value)
  } else if (a.kind === 'delete') await remove(a.node)
}

// Keys on the tree: F2 renames the selected row and Delete deletes it.
function onTreeKey(e: KeyboardEvent) {
  const n = loaded.value.find((r) => r.node.id === selected.value)?.node
  if (!n || asking.value) return
  if (e.key === 'F2' && canRename(n)) void ask('rename', n)
  else if (e.key === 'Delete' && canDelete(n)) void ask('delete', n)
  else return
  e.preventDefault()
}

// Drag and drop: a file or folder onto a folder, or onto the project or
// solution that stands for one.
const dragging = shallowRef<Node | null>(null)
const dropOn = ref('')

function onDragStart(n: Node, e: DragEvent) {
  if (!canRename(n)) return e.preventDefault()
  dragging.value = n
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', placeOf(n))
  }
}

function onDragOver(n: Node, e: DragEvent) {
  const from = dragging.value
  if (!from || !canDrop(from, n)) {
    dropOn.value = ''
    return
  }
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  dropOn.value = n.id
}

async function onDrop(n: Node) {
  const from = dragging.value
  dragging.value = null
  dropOn.value = ''
  if (!from || !canDrop(from, n)) return
  open.add(n.id)
  await move(from, n)
}

function onDragEnd() {
  dragging.value = null
  dropOn.value = ''
}

function closeMenu() {
  menu.value = null
}
onMounted(() => window.addEventListener('click', closeMenu))
onBeforeUnmount(() => window.removeEventListener('click', closeMenu))

function click(n: Node) {
  selected.value = n.id
  store.ui.selectedProject = n.kind === 'project' ? (n.project ?? null) : null
  if (expandable(n)) {
    if (open.has(n.id)) open.delete(n.id)
    else open.add(n.id)
  } else if (n.path && (n.kind === 'file' || n.kind === 'error' || n.kind === 'ref')) {
    void openPath(n.path)
  }
}

function solutionMissing() {
  return store.workspace?.kind === 'unity'
}

// New Script

const kinds = ref<{ ID: string; Label: string }[]>([])
const name = ref('')
const kind = ref('monobehaviour')
const nameInput = ref<HTMLInputElement>()
const creating = ref(false)

watch(
  () => store.ui.newScriptDir,
  async (dir) => {
    if (!dir) return
    if (!kinds.value.length) kinds.value = await call('script.kinds')
    name.value = ''
    await nextTick()
    nameInput.value?.focus()
  },
  { immediate: true },
)

async function create() {
  if (!name.value.trim() || creating.value) return
  creating.value = true
  try {
    const r = await call<{ path: string; warning?: string }>('script.new', { dir: store.ui.newScriptDir, name: name.value, kind: kind.value })
    if (r.warning) api.ui.toast('info', 'Script created', r.warning)
    store.ui.newScriptDir = ''
    await openPath(r.path)
    void loadSolution()
  } catch (err) {
    fail('New Script', err)
  } finally {
    creating.value = false
  }
}

defineExpose({ open, rows: loaded })
</script>

<template>
  <div class="panel" :class="{ side: props.side }">
    <div class="bar">
      <div v-if="!props.side" class="tabs">
        <button :class="{ on: store.ui.solutionTab === 'solution' }" @click="store.ui.solutionTab = 'solution'"><i class="codicon codicon-list-tree" /> Solution</button>
        <button :class="{ on: store.ui.solutionTab === 'graph' }" @click="store.ui.solutionTab = 'graph'"><i class="codicon codicon-type-hierarchy" /> Assemblies</button>
      </div>
      <template v-if="props.side || store.ui.solutionTab === 'solution'">
        <select v-if="store.solutions.length > 1" v-model="store.solutionPath" title="Solution">
          <option v-for="s in store.solutions" :key="s" :value="s" :title="s">{{ tail(rel(s) || basename(s)) }}</option>
        </select>
        <input v-model="filter" class="filter" placeholder="Filter files" spellcheck="false" />
        <button title="New Script in the solution's folder" :disabled="!store.workspace" @click="store.ui.newScriptDir = store.workspace!.root"><i class="codicon codicon-new-file" /></button>
        <button title="Track Active Item" :class="{ on: prefs.track }" @click="prefs.track = !prefs.track"><i class="codicon codicon-target" /></button>
        <button title="Collapse All" @click="collapseAll"><i class="codicon codicon-collapse-all" /></button>
        <button
          v-if="packages"
          :title="`${prefs.packages ? 'Hide' : 'Show'} the ${packages} package projects (Unity's registry, git and built-in packages)`"
          :class="{ on: prefs.packages }"
          @click="prefs.packages = !prefs.packages"
        >
          <i class="codicon codicon-package" />
        </button>
        <button title="Refresh" @click="loadSolution()"><i class="codicon codicon-refresh" :class="{ 'codicon-modifier-spin': store.busy.solution }" /></button>
      </template>
    </div>

    <form v-if="store.ui.newScriptDir" class="new" @submit.prevent="create">
      <span class="where" :title="store.ui.newScriptDir"><span>New script in</span><span class="tail"><bdi>{{ rel(store.ui.newScriptDir) || basename(store.ui.newScriptDir) }}</bdi></span></span>
      <input ref="nameInput" v-model="name" placeholder="Name" spellcheck="false" @keydown.esc="store.ui.newScriptDir = ''" />
      <select v-model="kind">
        <option v-for="k in kinds" :key="k.ID" :value="k.ID">{{ k.Label }}</option>
      </select>
      <button type="submit" class="primary" :disabled="!name.trim() || creating">Create</button>
      <button type="button" @click="store.ui.newScriptDir = ''">Cancel</button>
    </form>

    <form v-if="asking" class="new ask" @submit.prevent="answer">
      <span class="where" :title="askText(asking)">{{ askText(asking) }}</span>
      <template v-if="naming(asking.kind)">
        <input ref="askInput" v-model="asking.value" placeholder="Name" spellcheck="false" :class="{ bad: askError }" :title="askError" @keydown.esc="asking = null" />
        <button type="submit" class="primary" :disabled="!asking.value.trim() || !!askError">{{ asking.kind === 'rename' ? 'Rename' : 'Create' }}</button>
      </template>
      <button v-else type="submit" class="primary danger">Delete</button>
      <button type="button" @click="asking = null">Cancel</button>
    </form>

    <Graph v-if="!props.side && store.ui.solutionTab === 'graph'" />
    <div v-else ref="treeEl" class="tree" role="tree" tabindex="0" @scroll="onScroll" @keydown="onTreeKey">
      <p v-if="!store.workspace" class="empty">Open a folder to see its solution.</p>
      <p v-else-if="store.busy.solution && !store.solution" class="empty">Reading the solution…</p>
      <div v-else-if="!store.solution" class="empty">
        <p>{{ store.solutionError || 'No solution.' }}</p>
        <p v-if="solutionMissing()">
          Unity writes the solution for its external script editor. In Unity, open Edit › Preferences › External Tools, choose Visual Studio or Visual Studio Code there, tick the
          project files to generate, and press Regenerate project files. The Assemblies tab works without it.
        </p>
      </div>
      <template v-else>
        <div :style="{ height: range.from * ROW + 'px' }" />
        <div
          v-for="r in shown"
          :key="r.node.id"
          class="row"
          role="treeitem"
          :aria-expanded="expandable(r.node) ? r.open : undefined"
          :class="[r.node.kind, { selected: selected === r.node.id, drop: dropOn === r.node.id }]"
          :style="{ paddingLeft: 6 + r.depth * 14 + 'px' }"
          :title="r.node.title || r.node.path || r.node.dir || r.node.label"
          :draggable="canRename(r.node)"
          @click="click(r.node)"
          @contextmenu.prevent.stop="openMenu(r.node, $event)"
          @dragstart="onDragStart(r.node, $event)"
          @dragover="onDragOver(r.node, $event)"
          @dragleave="dropOn === r.node.id && (dropOn = '')"
          @drop.prevent="onDrop(r.node)"
          @dragend="onDragEnd"
        >
          <i class="chevron codicon" :class="expandable(r.node) ? (r.open ? 'codicon-chevron-down' : 'codicon-chevron-right') : ''" />
          <i class="codicon" :class="'codicon-' + r.node.icon" />
          <span class="label">{{ r.node.label }}</span>
          <span v-if="r.node.detail" class="detail">{{ r.node.detail }}</span>
          <button v-if="r.node.dir" class="add" title="New Script here" @click.stop="store.ui.newScriptDir = r.node.dir!"><i class="codicon codicon-new-file" /></button>
        </div>
        <div :style="{ height: (loaded.length - range.to) * ROW + 'px' }" />
      </template>
    </div>

    <div v-if="menu" class="menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @click.stop>
      <button v-for="e in entries(menu.node)" :key="e.label" :class="{ danger: e.danger }" @click="pick(e)">
        <i class="codicon" :class="'codicon-' + (e.checked === undefined ? e.icon : e.checked ? 'check' : 'blank')" />{{ e.label }}<span v-if="e.key" class="key">{{ e.key }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  font-size: 12px;
}
.bar,
.new {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border-bottom: 1px solid var(--border);
}
.tabs {
  display: flex;
  flex: none;
  gap: 2px;
  margin-right: 6px;
}
.tabs button {
  white-space: nowrap;
}
.bar select {
  min-width: 0;
  max-width: 40%;
}
button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 7px;
  border-radius: 4px;
  color: var(--text-dim);
}
button:hover:not(:disabled) {
  background: var(--bg-hover);
  color: var(--text);
}
button:disabled {
  opacity: 0.5;
}
.bar > button.on {
  background: var(--bg-active);
  color: var(--accent);
}
.menu {
  position: fixed;
  z-index: 95;
  display: flex;
  flex-direction: column;
  min-width: 220px;
  padding: 4px;
  background: var(--bg-raised);
  border: 1px solid var(--border-strong);
  border-radius: 7px;
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.5);
}
.menu button {
  gap: 8px;
  padding: 5px 9px;
  color: var(--text);
  text-align: left;
}
.menu button.danger:hover {
  color: var(--error, #e06c6c);
}
.menu .key {
  margin-left: auto;
  padding-left: 16px;
  color: var(--text-faint);
}
button.primary.danger {
  background: var(--error, #e06c6c);
  color: #fff;
}
.side .bar {
  flex-wrap: wrap;
  gap: 2px;
  padding: 0 8px 6px;
  border-bottom: none;
}
.side .bar > button {
  padding: 3px 5px;
}
.side .filter {
  order: -1;
  flex: 1;
  min-width: 90px;
  max-width: none;
  margin-right: 4px;
}
.side select {
  order: -2;
  flex-basis: 100%;
  min-width: 0;
  margin-bottom: 4px;
}
.tabs button.on {
  background: var(--bg-active);
  color: var(--text);
}
button.primary {
  background: var(--accent);
  color: var(--accent-ink, #000);
}
input,
select {
  background: var(--bg);
  color: var(--text);
  border: 1px solid var(--border-strong);
  border-radius: 4px;
  padding: 2px 6px;
  font: inherit;
}
.filter {
  flex: 1;
  min-width: 80px;
  max-width: 320px;
}
.where {
  display: flex;
  gap: 4px;
  min-width: 0;
  max-width: 40%;
  color: var(--text-dim);
  white-space: nowrap;
}
.where > span:first-child {
  flex: none;
}
.ask .where {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
}
input.bad {
  border-color: var(--error, #e06c6c);
}
/* A path too long for its line loses its start, not its file name:
   …/Scripts/Runtime/Game.asmdef. The bdi inside keeps the path's own
   order in the right-to-left box. */
.tail {
  display: block;
  min-width: 0;
  direction: rtl;
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.tree {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 2px 0;
}
.tree:focus {
  outline: none;
}
.row {
  display: flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding-right: 8px;
  cursor: pointer;
  white-space: nowrap;
  color: var(--text);
}
.row:hover {
  background: var(--bg-hover);
}
.row.selected {
  background: var(--bg-active);
}
.row.drop {
  background: var(--bg-active);
  outline: 1px dashed var(--accent);
  outline-offset: -1px;
}
.row .chevron {
  width: 14px;
  color: var(--text-faint);
}
.row .codicon:not(.chevron) {
  color: var(--text-dim);
}
.row.project .codicon:not(.chevron) {
  color: var(--accent);
}
.row.error .codicon:not(.chevron) {
  color: var(--warning, #d7a14a);
}
.label {
  overflow: hidden;
  text-overflow: ellipsis;
}
.detail {
  color: var(--text-faint);
  overflow: hidden;
  text-overflow: ellipsis;
}
.row.error .detail {
  color: var(--warning, #d7a14a);
}
.add {
  margin-left: auto;
  visibility: hidden;
  padding: 1px 4px;
}
.row:hover .add {
  visibility: visible;
}
.empty {
  color: var(--text-dim);
  padding: 8px 12px;
  max-width: 720px;
  line-height: 1.5;
  white-space: normal;
}
.empty p {
  margin: 0 0 6px;
}
</style>
