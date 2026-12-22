<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, call, fail, jobOutput, load, relative, restartServer, store, type Interpreter } from './api'
import { job } from './jobs'
import LogView from './LogView.vue'

const found = ref<Interpreter[]>([])
const download = ref<string[]>([])
const loading = ref(false)
const name = ref('.venv')
const python = ref('')

const current = computed(() => store.project?.interpreter?.path)
const bases = computed(() => found.value.filter((i) => !i.venv && !i.conda))

async function read() {
  loading.value = true
  try {
    const r = await call<{ found: Interpreter[] | null; download: string[] | null }>('interpreters')
    found.value = r.found ?? []
    download.value = r.download ?? []
  } catch (err) {
    fail('Interpreters', err)
  } finally {
    loading.value = false
  }
}
watch(() => store.environment, read, { immediate: true })

async function use(path: string) {
  try {
    await call('setInterpreter', { path })
    await load()
    store.environment++
    void restartServer()
  } catch (err) {
    fail('Use interpreter', err)
  }
}
async function browse() {
  const path = await api.ui.prompt?.({ title: 'Path of a Python, or of an environment’s folder', placeholder: '/path/to/python' })
  if (path) await use(path.trim())
}
async function create(recreate = false, folder = name.value, from = python.value) {
  if (await job('createEnvironment', { name: folder, python: from, recreate })) return
}
async function start() {
  const there = found.value.some((i) => i.local && i.venv && relative(i.prefix) === name.value)
  if (!there) return create()
  if (await sure(`${name.value} is there already`, 'Recreating it removes every package in it.', 'Recreate')) await create(true)
}
async function recreate(i: Interpreter) {
  if (await sure(`Recreate ${relative(i.prefix)}?`, 'This removes every package in it. Install the requirements again after.', 'Recreate')) await create(true, relative(i.prefix), i.path)
}
async function remove(i: Interpreter) {
  if (!(await sure(`Delete ${relative(i.prefix)}?`, `This deletes the folder ${i.prefix} with every package in it.`, 'Delete'))) return
  try {
    await call('deleteEnvironment', { prefix: i.prefix })
    await load()
    store.environment++
    void restartServer()
  } catch (err) {
    fail('Delete environment', err)
  }
}
async function sure(title: string, message: string, label: string) {
  return (await api.ui.ask?.({ title, message: [message], actions: [{ id: 'yes', label, primary: true }] })) === 'yes'
}
</script>

<template>
  <div>
    <form class="bar" @submit.prevent="start">
      <span>New environment</span>
      <input v-model="name" aria-label="Folder" spellcheck="false" size="10" />
      <select v-model="python" aria-label="Python version">
        <option value="">Any Python</option>
        <optgroup v-if="bases.length" label="Installed"><option v-for="i in bases" :key="i.path" :value="i.path">{{ i.version }} ({{ i.path }})</option></optgroup>
        <optgroup label="Found or downloaded by uv"><option v-for="v in download" :key="v" :value="v">{{ v }}</option></optgroup>
      </select>
      <button class="primary" :disabled="!!store.job || !name.trim()">Create</button>
      <span class="grow" />
      <button type="button" @click="browse"><i class="codicon codicon-folder-opened" />Other…</button>
      <button type="button" :disabled="loading" title="Look again" @click="read"><i class="codicon codicon-refresh" /></button>
    </form>
    <p v-if="store.project!.problem" class="notice"><i class="codicon codicon-warning warn" />{{ store.project!.problem }}</p>
    <LogView v-if="store.job || store.jobError" :log="jobOutput" />
    <div v-else class="scroll">
      <p v-if="!found.length" class="empty">{{ loading ? 'Looking for Python…' : 'No Python was found. Create an environment above: uv downloads the Python for it.' }}</p>
      <table v-else>
        <thead><tr><th /><th>Python</th><th>Kind</th><th>Path</th><th /></tr></thead>
        <tbody>
          <tr v-for="i in found" :key="i.path">
            <td><i v-if="i.path === current" class="codicon codicon-check good" title="In use" /></td>
            <td>{{ i.version }}</td>
            <td>{{ i.kind }}</td>
            <td class="cut dim" :title="i.path">{{ relative(i.path) }}</td>
            <td class="num">
              <button :disabled="i.path === current || !!store.job" @click="use(i.path)">Use</button>
              <template v-if="i.local && i.venv">
                <button :disabled="!!store.job || relative(i.prefix).includes('/')" title="Recreate" @click="recreate(i)"><i class="codicon codicon-debug-restart" /></button>
                <button :disabled="!!store.job" title="Delete" @click="remove(i)"><i class="codicon codicon-trash" /></button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
