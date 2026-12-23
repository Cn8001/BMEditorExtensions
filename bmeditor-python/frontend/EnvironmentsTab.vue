<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { call, fail, jobOutput, relative, store, type Interpreter } from './api'
import { browseInterpreter, createEnvironment, deleteEnvironment, recreateEnvironment, useInterpreter } from './jobs'
import LogView from './LogView.vue'

const found = ref<Interpreter[]>([])
const download = ref<string[]>([])
const loading = ref(false)
const adding = ref(false)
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

const start = () => createEnvironment(name.value.trim(), python.value, found.value.some((i) => i.local && i.venv && relative(i.prefix) === name.value.trim()))
</script>

<template>
  <div>
    <div class="bar">
      <button :class="{ on: adding }" :aria-expanded="adding" @click="adding = !adding"><i class="codicon codicon-add" />New environment</button>
      <button @click="browseInterpreter()"><i class="codicon codicon-folder-opened" />Another Python…</button>
      <span class="grow" />
      <button :disabled="loading" title="Look again" @click="read"><i class="codicon codicon-refresh" /></button>
    </div>
    <form v-if="adding" class="bar" @submit.prevent="start">
      <span class="dim">A folder with this project's own packages.</span>
      <input v-model="name" aria-label="Folder" title="Folder" spellcheck="false" size="10" />
      <select v-model="python" aria-label="Python version">
        <option value="">Any Python</option>
        <optgroup v-if="bases.length" label="Installed"><option v-for="i in bases" :key="i.path" :value="i.path">{{ i.version }} ({{ i.path }})</option></optgroup>
        <optgroup label="Found or downloaded by uv"><option v-for="v in download" :key="v" :value="v">{{ v }}</option></optgroup>
      </select>
      <button class="primary" :disabled="!!store.job || !name.trim()">Create</button>
    </form>
    <p v-if="store.project!.problem" class="notice"><i class="codicon codicon-warning warn" />{{ store.project!.problem }}</p>
    <LogView v-if="store.job || store.jobError" :log="jobOutput" />
    <div v-else class="scroll">
      <p v-if="!found.length" class="empty">{{ loading ? 'Looking for Python…' : 'No Python was found. Make a new environment above: Python is downloaded for it.' }}</p>
      <table v-else>
        <thead><tr><th /><th>Python</th><th>Kind</th><th>Path</th><th /></tr></thead>
        <tbody>
          <tr v-for="i in found" :key="i.path">
            <td><i v-if="i.path === current" class="codicon codicon-check good" title="In use" /></td>
            <td>{{ i.version }}</td>
            <td>{{ i.kind }}</td>
            <td class="cut dim" :title="i.path">{{ relative(i.path) }}</td>
            <td class="num">
              <button :disabled="i.path === current || !!store.job" @click="useInterpreter(i.path)">Use</button>
              <template v-if="i.local && i.venv">
                <button :disabled="!!store.job || relative(i.prefix).includes('/')" title="Recreate" @click="recreateEnvironment(i)"><i class="codicon codicon-debug-restart" /></button>
                <button :disabled="!!store.job" title="Delete" @click="deleteEnvironment(i)"><i class="codicon codicon-trash" /></button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
