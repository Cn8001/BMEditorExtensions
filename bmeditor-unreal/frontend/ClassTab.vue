<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { api, call, fail, store } from './api'

interface Kind {
  id: string
  label: string
  base: string
}

const kinds = ref<Kind[]>([])
const busy = ref(false)
const c = reactive({ kind: 'actor', name: '', module: '', folder: '' })

const norm = (s: string) => s.replace(/\\/g, '/').toLowerCase()

// The module and folder of the open file, as the class most often goes
// beside it.
function here() {
  const modules = store.project!.modules
  c.module = modules[0]?.name ?? ''
  const path = api.ui.activeTab()?.path.replace(/\\/g, '/') ?? ''
  const m = modules.filter((x) => norm(path).startsWith(norm(x.dir) + '/')).sort((a, b) => b.dir.length - a.dir.length)[0]
  if (!m) return
  c.module = m.name
  c.folder = path.slice(m.dir.length + 1).split('/').slice(0, -1).join('/').replace(/^(Public|Private)(\/|$)/i, '')
}

onMounted(async () => {
  here()
  try {
    kinds.value = await call<Kind[]>('class.kinds')
  } catch (err) {
    fail('New C++ Class', err)
  }
})

const prefixed = computed(() => (kinds.value.find((k) => k.id === c.kind)?.base[0] ?? 'F') + (c.name.trim() || 'Name'))

async function create() {
  if (!c.name.trim() || busy.value) return
  busy.value = true
  try {
    const r = await call<{ header: string; source: string }>('class.new', { ...c })
    c.name = ''
    await api.session.openFile(r.source)
    await api.session.openFile(r.header)
    api.ui.toast('info', 'Class created', 'Unreal › Generate Project Files adds it to the solution and IntelliSense.')
  } catch (err) {
    fail('New C++ Class', err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <p v-if="!store.project!.modules.length" class="empty">The project has no C++ module. Add its first class in the Unreal Editor: Tools › New C++ Class.</p>
  <form v-else @submit.prevent="create">
    <div class="fields">
      <label>Parent<select v-model="c.kind"><option v-for="k in kinds" :key="k.id" :value="k.id">{{ k.label }}</option></select></label>
      <label>Name<input v-model="c.name" placeholder="Enemy" spellcheck="false" /></label>
      <label>Module<select v-model="c.module"><option v-for="m in store.project!.modules" :key="m.dir">{{ m.name }}</option></select></label>
      <label>Folder in the module<input v-model="c.folder" placeholder="its top" spellcheck="false" /></label>
    </div>
    <div class="checks" />
    <div class="go">
      <button type="submit" class="primary" :disabled="!c.name.trim() || busy"><i class="codicon codicon-add" />Create</button>
      <small>{{ prefixed }}, from the engine's own template</small>
    </div>
  </form>
</template>
