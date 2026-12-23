<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { call, fail, jobOutput, store } from './api'
import { createRequirements, installRequirements, job } from './jobs'
import LogView from './LogView.vue'

interface Package {
  name: string
  version: string
  summary: string
  requires: string[] | null
  editable?: boolean
  top: boolean
}

const list = ref<Package[]>([])
const latest = ref<Record<string, string>>({})
const loading = ref(false)
const checking = ref(false)
const everything = ref(false) // also what other packages brought
const extra = ref(false)
const names = ref('') // to install; what is typed also filters the list
const dev = ref(false)
const log = ref(false)
const file = ref('')
const create = ref('')

const uvProject = computed(() => store.project?.manager === 'uv project')
const key = (n: string) => n.toLowerCase().replace(/[-_.]+/g, '-')
const shown = computed(() => {
  const f = names.value.trim().toLowerCase()
  const hits = list.value.filter((p) => p.name.toLowerCase().includes(f))
  if (f && hits.length) return hits
  return list.value.filter((p) => everything.value || p.top)
})
const old = computed(() => list.value.filter((p) => latest.value[key(p.name)]))

let reads = 0
async function read() {
  const mine = ++reads
  loading.value = true
  try {
    const got = await call<Package[]>('packages')
    if (mine === reads) list.value = got ?? []
  } catch (err) {
    if (mine === reads) fail('Packages', err)
  } finally {
    if (mine === reads) loading.value = false
  }
}
async function check() {
  checking.value = true
  try {
    const got = await call<Record<string, string>>('outdated')
    latest.value = Object.fromEntries(Object.entries(got ?? {}).map(([n, v]) => [key(n), v]))
  } catch (err) {
    fail('Check for updates', err)
  } finally {
    checking.value = false
  }
}
watch(() => [store.environment, store.project?.interpreter?.path], () => ((latest.value = {}), read()), { immediate: true })
watch(() => store.project?.requirements, (r) => (file.value = r?.includes(file.value) ? file.value : (r?.find((f) => f === 'requirements.txt') ?? r?.[0] ?? '')), { immediate: true })
watch(() => store.job, (j) => j && (log.value = true))
watch(() => store.jobError, (e) => e && (log.value = true))

// A name may carry a version with spaces: "django >= 5" is one package.
function split(text: string): string[] {
  return text.replace(/\s*([<>=!~]=?=?|,)\s*/g, '$1').split(/\s+/).filter(Boolean)
}
async function install() {
  if (names.value.trim() && (await job('install', { names: split(names.value), dev: dev.value }))) names.value = ''
}
function make() {
  const from = create.value as 'top' | 'all' | 'imports' | ''
  create.value = ''
  if (from) void createRequirements(from)
}
</script>

<template>
  <div>
    <div v-if="store.project!.missing.length" class="notice">
      <i class="codicon codicon-warning warn" />
      <span class="grow">Not installed: {{ store.project!.missing.slice(0, 6).join(', ') }}{{ store.project!.missing.length > 6 ? ` and ${store.project!.missing.length - 6} more` : '' }}</span>
      <button class="primary" :disabled="!!store.job" @click="uvProject ? job('sync') : installRequirements(file)">Install them</button>
    </div>
    <div class="bar">
      <form class="add" @submit.prevent="install">
        <input v-model="names" aria-label="Packages to install" placeholder="Package name, such as requests" spellcheck="false" />
        <button class="primary" :disabled="!!store.job || !names.trim()">Install</button>
      </form>
      <button v-if="old.length" :disabled="!!store.job" @click="job('upgrade', { names: old.map((p) => p.name) })"><i class="codicon codicon-arrow-up" />Update all {{ old.length }}</button>
      <button v-else :disabled="checking || !list.length" @click="check"><i class="codicon" :class="checking ? 'codicon-loading codicon-modifier-spin' : 'codicon-search'" />Check for updates</button>
      <span class="grow" />
      <button v-if="jobOutput.lines.length" :class="{ on: log }" @click="log = !log">Install log</button>
      <button :class="{ on: extra }" :aria-expanded="extra" @click="extra = !extra">Options<i class="codicon" :class="extra ? 'codicon-chevron-up' : 'codicon-chevron-down'" /></button>
    </div>
    <div v-if="extra" class="bar">
      <label title="Show what other packages brought too"><input v-model="everything" type="checkbox" /> Show all</label>
      <label v-if="uvProject" title="Install into the dev group: tools the program itself does not need"><input v-model="dev" type="checkbox" /> For development only</label>
      <button v-if="uvProject" :disabled="!!store.job" title="uv sync: make the environment match uv.lock" @click="job('sync')"><i class="codicon codicon-sync" />Sync</button>
      <button v-if="uvProject" :disabled="!!store.job" title="uv lock: write uv.lock again" @click="job('lock')"><i class="codicon codicon-lock" />Lock</button>
      <template v-if="file">
        <select v-if="store.project!.requirements.length > 1" v-model="file" aria-label="Requirements file"><option v-for="f in store.project!.requirements" :key="f">{{ f }}</option></select>
        <button :disabled="!!store.job" @click="installRequirements(file)"><i class="codicon codicon-cloud-download" />Install {{ file }}</button>
      </template>
      <select v-model="create" aria-label="Create requirements.txt" :disabled="!store.project!.interpreter" @change="make">
        <option value="" disabled>Create requirements.txt…</option>
        <option value="imports">From what my code imports</option>
        <option value="top">From what I installed</option>
        <option value="all">From everything, exact versions (freeze)</option>
      </select>
      <span class="dim">Uses {{ store.project!.manager }}</span>
    </div>
    <LogView v-if="log && jobOutput.lines.length" :log="jobOutput" />
    <div v-else class="scroll">
      <p v-if="!store.project!.interpreter" class="empty">No packages yet. Type a name above and press Enter: a place for them is made in this project.</p>
      <p v-else-if="!shown.length" class="empty">{{ loading ? 'Reading the packages…' : 'No packages yet. Type a name above and press Enter.' }}</p>
      <table v-else>
        <thead><tr><th>Package</th><th>Version</th><th>What it is</th><th /></tr></thead>
        <tbody>
          <tr v-for="p in shown" :key="p.name">
            <td :title="p.requires?.length ? 'Needs ' + p.requires.join(', ') : ''">{{ p.name }}</td>
            <td>{{ p.version }}<span v-if="p.editable" class="dim"> editable</span></td>
            <td class="cut dim" :title="p.summary">{{ p.summary }}</td>
            <td class="num">
              <button v-if="latest[key(p.name)]" :disabled="!!store.job" :title="`Update ${p.name}`" @click="job('upgrade', { names: [p.name] })"><i class="codicon codicon-arrow-up" />Update to {{ latest[key(p.name)] }}</button>
              <button :disabled="!!store.job" :title="`Remove ${p.name}`" @click="job('uninstall', { names: [p.name] })"><i class="codicon codicon-trash" /></button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.bmx-python .add { display: flex; align-items: center; gap: 6px; }
.bmx-python .add input:not([type='checkbox']) { width: 240px; }
.bmx-python label { display: inline-flex; align-items: center; gap: 4px; color: var(--text-dim); }
</style>
