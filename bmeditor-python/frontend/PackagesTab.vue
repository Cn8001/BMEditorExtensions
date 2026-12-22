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
const filter = ref('')
const topOnly = ref(true)
const names = ref('')
const dev = ref(false)
const log = ref(false)
const file = ref('')
const create = ref('')

const uvProject = computed(() => store.project?.manager === 'uv project')
const key = (n: string) => n.toLowerCase().replace(/[-_.]+/g, '-')
const shown = computed(() => {
  const f = filter.value.trim().toLowerCase()
  return list.value.filter((p) => (f ? p.name.toLowerCase().includes(f) || p.summary?.toLowerCase().includes(f) : !topOnly.value || p.top))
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
      <button class="primary" :disabled="!!store.job" @click="uvProject ? job('sync') : installRequirements(file)">{{ uvProject ? 'uv sync' : 'Install requirements' }}</button>
    </div>
    <div class="bar">
      <form class="add" @submit.prevent="install">
        <input v-model="names" aria-label="Packages to install" placeholder='Install: requests "django>=5"' spellcheck="false" />
        <label v-if="uvProject" title="Add to the dev group"><input v-model="dev" type="checkbox" /> dev</label>
        <button class="primary" :disabled="!!store.job || !names.trim()">Install</button>
      </form>
      <button v-if="uvProject" :disabled="!!store.job" title="uv sync: make the environment match uv.lock" @click="job('sync')"><i class="codicon codicon-sync" />Sync</button>
      <button v-if="uvProject" :disabled="!!store.job" title="uv lock: write uv.lock again" @click="job('lock')"><i class="codicon codicon-lock" />Lock</button>
      <template v-if="file">
        <select v-if="store.project!.requirements.length > 1" v-model="file" aria-label="Requirements file"><option v-for="f in store.project!.requirements" :key="f">{{ f }}</option></select>
        <button :disabled="!!store.job" @click="installRequirements(file)"><i class="codicon codicon-cloud-download" />Install {{ file }}</button>
      </template>
      <select v-model="create" aria-label="Create requirements.txt" :disabled="!store.project!.interpreter" @change="make">
        <option value="" disabled>Create requirements.txt…</option>
        <option value="imports">From the project's imports</option>
        <option value="top">From the environment, top level</option>
        <option value="all">From the environment, everything (freeze)</option>
      </select>
      <span class="grow" />
      <span class="dim">{{ store.project!.manager }}</span>
    </div>
    <div class="bar">
      <input v-model="filter" aria-label="Filter packages" placeholder="Filter" spellcheck="false" />
      <label title="Leave out what other packages brought"><input v-model="topOnly" type="checkbox" /> Top level only</label>
      <button :disabled="checking || !list.length" @click="check"><i class="codicon" :class="checking ? 'codicon-loading codicon-modifier-spin' : 'codicon-search'" />Check for updates</button>
      <button v-if="old.length" :disabled="!!store.job" @click="job('upgrade', { names: old.map((p) => p.name) })"><i class="codicon codicon-arrow-up" />Upgrade all {{ old.length }}</button>
      <span class="grow" />
      <button v-if="jobOutput.lines.length" :class="{ on: log }" @click="log = !log">Install log</button>
    </div>
    <LogView v-if="log && jobOutput.lines.length" :log="jobOutput" />
    <div v-else class="scroll">
      <p v-if="!store.project!.interpreter" class="empty">There is no Python environment here yet. Installing a package offers to create one.</p>
      <p v-else-if="!shown.length" class="empty">{{ loading ? 'Reading the packages…' : filter ? 'No package matches.' : 'No packages are installed.' }}</p>
      <table v-else>
        <thead><tr><th>Package</th><th>Version</th><th>Latest</th><th>Summary</th><th /></tr></thead>
        <tbody>
          <tr v-for="p in shown" :key="p.name">
            <td :title="p.requires?.length ? 'Needs ' + p.requires.join(', ') : ''">{{ p.name }}</td>
            <td>{{ p.version }}<span v-if="p.editable" class="dim"> editable</span></td>
            <td class="warn">{{ latest[key(p.name)] }}</td>
            <td class="cut dim" :title="p.summary">{{ p.summary }}</td>
            <td class="num">
              <button v-if="latest[key(p.name)]" :disabled="!!store.job" :title="`Upgrade ${p.name}`" @click="job('upgrade', { names: [p.name] })"><i class="codicon codicon-arrow-up" /></button>
              <button :disabled="!!store.job" :title="`Uninstall ${p.name}`" @click="job('uninstall', { names: [p.name] })"><i class="codicon codicon-trash" /></button>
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
