<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, call, fail, isPython, relative, store, type Configuration, type Kind, type Project } from './api'
import { debug, idle, run, select } from './jobs'
import { say } from './remote'

const kinds: Record<Kind, { label: string; target: string; hint: string }> = {
  file: { label: 'Python file', target: 'File', hint: 'app.py, or ${file} for the open one' },
  module: { label: 'Module (-m)', target: 'Module', hint: 'package.module' },
  pytest: { label: 'pytest', target: 'Path', hint: 'tests, or empty for all' },
  django: { label: 'Django', target: 'manage.py', hint: 'manage.py' },
  flask: { label: 'Flask', target: 'App', hint: 'app or package.module:app' },
  fastapi: { label: 'FastAPI', target: 'App', hint: 'main:app' },
  script: { label: 'Entry point', target: 'Function', hint: 'package.module:function' },
  command: { label: 'Shell command', target: 'Command', hint: 'ruff check .' },
}

const own = ref<Configuration[]>([])
const at = ref('') // the shown one's name
const dirty = ref(false)
const more = ref(false)

watch(
  () => store.project,
  (p) => {
    if (dirty.value || !p) return
    own.value = p.configurations.filter((c) => !c.origin).map((c) => ({ ...c }))
    if (!p.configurations.some((c) => c.name === at.value)) at.value = p.selected
  },
  { immediate: true },
)
const given = computed(() => (store.project?.configurations ?? []).filter((c) => c.origin && !own.value.some((o) => o.name === c.name)))
const all = computed(() => [...own.value, ...given.value])
const shown = computed(() => all.value.find((c) => c.name === at.value) ?? all.value[0])
const editable = computed(() => !!shown.value && own.value.includes(shown.value))
const env = computed({
  get: () => (shown.value?.env ?? []).join('\n'),
  set: (v) => (shown.value!.env = v.split('\n')),
})

function free(name: string) {
  let n = name
  for (let i = 2; all.value.some((c) => c.name === n); i++) n = `${name} ${i}`
  return n
}
function add(from?: Configuration) {
  const tab = api.ui.activeTab()
  const c: Configuration = from ? { ...from, env: [...(from.env ?? [])], name: free(from.name), origin: '' } : { name: free('New'), kind: 'file', target: isPython(tab) ? relative(tab!.path) : '' }
  own.value.push(c)
  at.value = c.name
  dirty.value = true
}
function rename(name: string) {
  if (!shown.value) return
  shown.value.name = name
  at.value = name
  dirty.value = true
}
function remove() {
  own.value = own.value.filter((c) => c !== shown.value)
  at.value = ''
  dirty.value = true
}
async function save(): Promise<boolean> {
  const names = own.value.map((c) => c.name.trim())
  if (names.some((n) => !n) || new Set(names).size !== names.length) {
    say('error', 'Each configuration needs a name of its own.')
    return false
  }
  try {
    const list = own.value.map((c) => ({ ...c, name: c.name.trim(), env: (c.env ?? []).map((e) => e.trim()).filter(Boolean) }))
    const p = await call<Project>('saveConfigurations', { configurations: list })
    dirty.value = false
    store.project = p
    return true
  } catch (err) {
    fail('Save configurations', err)
    return false
  }
}
async function go(start: (t: { name: string }) => unknown) {
  if (dirty.value && !(await save())) return
  await select(shown.value.name)
  await start({ name: shown.value.name })
}
</script>

<template>
  <div class="split">
    <div class="list scroll">
      <button v-for="c in all" :key="c.name" :class="{ on: c === shown }" @click="at = c.name">{{ c.name || '(no name)' }}<span class="dim">{{ c.origin === 'task' ? 'pyproject' : c.origin ? 'found' : '' }}</span></button>
      <button @click="add()"><i class="codicon codicon-add" />Add</button>
    </div>
    <form v-if="shown" class="scroll form" @submit.prevent="save" @input="dirty = true">
      <p v-if="!editable" class="note dim">Found in the project. <button type="button" @click="add(shown)">Copy to edit</button></p>
      <div class="fields">
        <label>Name<input :disabled="!editable" :value="shown.name" @input="rename(($event.target as HTMLInputElement).value)" /></label>
        <label>Kind<select :disabled="!editable" v-model="shown.kind"><option v-for="(k, id) in kinds" :key="id" :value="id">{{ k.label }}</option></select></label>
        <label>{{ kinds[shown.kind].target }}<input :disabled="!editable" v-model="shown.target" :placeholder="kinds[shown.kind].hint" spellcheck="false" /></label>
        <label>Arguments<input :disabled="!editable" v-model="shown.args" spellcheck="false" /></label>
        <button type="button" class="fold" :aria-expanded="more" @click="more = !more"><i class="codicon" :class="more ? 'codicon-chevron-down' : 'codicon-chevron-right'" />Environment, folder and Python options</button>
        <template v-if="more">
        <label>Environment<textarea :disabled="!editable" v-model="env" rows="3" placeholder="NAME=value, one a line" spellcheck="false" /></label>
        <label>.env file<input :disabled="!editable" v-model="shown.envFile" placeholder=".env" spellcheck="false" /></label>
        <label>Working folder<input :disabled="!editable" v-model="shown.cwd" placeholder="The project's folder" spellcheck="false" /></label>
        <label>Python options<input :disabled="!editable" v-model="shown.pythonArgs" placeholder="-X dev" spellcheck="false" /></label>
        </template>
      </div>
      <div class="acts">
        <button class="primary" :disabled="!dirty">Save</button>
        <button type="button" :disabled="!idle()" @click="go(run)"><i class="codicon codicon-play good" />Run</button>
        <button type="button" :disabled="!idle() || shown.kind === 'command'" @click="go(debug)"><i class="codicon codicon-debug-alt" />Debug</button>
        <button v-if="editable" type="button" @click="remove"><i class="codicon codicon-trash" />Delete</button>
        <span class="dim">Saved in .bmeditor-python.json</span>
      </div>
    </form>
  </div>
</template>

<style scoped>
.bmx-python .split { flex-direction: row; }
.bmx-python .list { flex: 0 0 220px; display: flex; flex-direction: column; gap: 1px; padding: 6px; border-right: 1px solid var(--border); }
.bmx-python .list button .dim { margin-left: auto; }
.bmx-python .form { padding: 8px 14px; }
.bmx-python .fields { display: grid; gap: 6px; max-width: 620px; border: none; padding: 0; margin: 0; }
.bmx-python .fields label { display: grid; grid-template-columns: 120px 1fr; align-items: center; color: var(--text-dim); }
.bmx-python .fold { justify-self: start; padding-left: 0; }
.bmx-python textarea { font-family: var(--font-mono); resize: vertical; }
.bmx-python .acts { display: flex; align-items: center; gap: 6px; margin-top: 10px; }
.bmx-python .note { margin: 0 0 8px; }
</style>
