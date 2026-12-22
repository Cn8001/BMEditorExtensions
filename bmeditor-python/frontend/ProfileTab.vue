<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, call, fail, open, relative, store } from './api'
import { attachProcess, idle, profile } from './jobs'
import FlameGraph from './FlameGraph.vue'
import { bytes, functions, percent, profiles, type Profile } from './profile'

const p = computed(() => profiles.current)
const view = ref<'flame' | 'functions' | 'lines'>('flame')
const when = ref<'atPeak' | 'atEnd'>('atPeak')
const attach = ref(false)
const seconds = ref(10)
const processes = ref<{ pid: number; command: string }[] | null>(null)

const hot = computed(() => (p.value?.kind === 'cpu' ? functions(p.value).slice(0, 300) : []))
const lines = computed(() => [...(p.value?.lines ?? [])].sort((a, b) => b[2] - a[2] || b[3] - a[3]).slice(0, 300))
const memory = computed(() => p.value?.[when.value] ?? [])
const ms = (n: number) => `${((n / Math.max(1, p.value?.samples ?? 1)) * (p.value?.seconds ?? 0) * 1000).toFixed(0)} ms`

async function list() {
  attach.value = !attach.value
  if (attach.value) await look()
}
async function look() {
  processes.value = null
  try {
    processes.value = await call('processes')
  } catch (err) {
    processes.value = []
    fail('Processes', err)
  }
}
async function spy(pid: number, title: string) {
  try {
    await call('profileProcess', { pid, seconds: seconds.value, title })
    attach.value = false
    store.view = 'run'
  } catch (err) {
    fail('Profile process', err)
  }
}
async function openFile() {
  const file = await api.ui.prompt?.({ title: 'A py-spy recording made with --format raw', value: `${store.project?.root}/profile.txt` })
  if (!file) return
  try {
    profiles.current = await call<Profile>('openProfile', { file })
  } catch (err) {
    fail('Open profile', err)
  }
}
</script>

<template>
  <div>
    <div class="bar">
      <button :disabled="!idle()" @click="profile('cpu')"><i class="codicon codicon-flame" />Time</button>
      <button :disabled="!idle()" @click="profile('mem')"><i class="codicon codicon-graph" />Memory</button>
      <button :class="{ on: attach }" @click="list"><i class="codicon codicon-server-process" />Running process</button>
      <button @click="openFile"><i class="codicon codicon-folder-opened" />Open…</button>
      <template v-if="p && !attach">
        <span class="grow" />
        <template v-if="p.kind === 'cpu'">
          <span class="dim" title="C code that does not let go of Python's lock delays the samples">{{ p.title }}, {{ p.seconds.toFixed(1) }} s, {{ p.samples }} samples</span>
          <button :class="{ on: view === 'flame' }" @click="view = 'flame'">Flame graph</button>
          <button :class="{ on: view === 'functions' }" @click="view = 'functions'">Functions</button>
          <button :class="{ on: view === 'lines' }" @click="view = 'lines'">Lines</button>
        </template>
        <template v-else>
          <span class="dim">{{ p.title }}, peak {{ bytes(p.peak ?? 0) }}, {{ bytes(p.end ?? 0) }} at the end</span>
          <button :class="{ on: when === 'atPeak' }" @click="when = 'atPeak'">Near the peak</button>
          <button :class="{ on: when === 'atEnd' }" @click="when = 'atEnd'">At the end</button>
        </template>
        <button title="Close the profile and its notes in the editor" @click="profiles.current = null"><i class="codicon codicon-close" /></button>
      </template>
    </div>
    <div v-if="attach" class="scroll">
      <div class="bar"><label>Record <input v-model.number="seconds" type="number" min="1" max="600" /> seconds</label><button title="Look again" @click="look"><i class="codicon codicon-refresh" /></button></div>
      <p v-if="!processes?.length" class="empty">{{ processes ? 'No Python program is running.' : 'Looking…' }}</p>
      <table v-else>
        <tbody>
          <tr v-for="r in processes" :key="r.pid">
            <td class="num">{{ r.pid }}</td>
            <td class="cut" :title="r.command">{{ r.command }}</td>
            <td class="num"><button :disabled="!idle()" @click="spy(r.pid, r.command)"><i class="codicon codicon-flame" />Profile</button><button :disabled="!idle()" @click="attachProcess(r.pid, r.command)"><i class="codicon codicon-debug-alt" />Debug</button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!p" class="empty">Time samples the program many times a second and shows where it was: a flame graph, functions and lines. Memory shows the lines that hold the most. Both run the selected configuration; Stop keeps what was measured so far.</p>
    <div v-else-if="p.kind === 'mem'" class="scroll">
      <table>
        <thead><tr><th>Line</th><th class="num">Size</th><th class="num">Of the total</th><th class="num">Blocks</th></tr></thead>
        <tbody>
          <tr v-for="[file, line, size, count] in memory" :key="file + line" class="link" @click="open(file, line)"><td class="cut">{{ relative(file) }}:{{ line }}</td><td class="num">{{ bytes(size) }}</td><td class="num">{{ percent(size, (when === 'atPeak' ? p.peak : p.end) ?? 0) }}</td><td class="num">{{ count }}</td></tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!p.samples" class="empty">The program ended before a sample was taken.</p>
    <FlameGraph v-else-if="view === 'flame'" :profile="p" />
    <div v-else class="scroll">
      <table>
        <thead><tr><th>{{ view === 'lines' ? 'Line' : 'Function' }}</th><th class="num">Itself</th><th class="num" /><th class="num">With calls</th><th class="num" /></tr></thead>
        <tbody v-if="view === 'functions'">
          <tr v-for="h in hot" :key="h.frame" class="link" @click="open(p.frames![h.frame][1], p.frames![h.frame][2])"><td class="cut">{{ p.frames![h.frame][0] }} <span class="dim">{{ relative(p.frames![h.frame][1]) }}</span></td><td class="num">{{ percent(h.own, p.samples) }}</td><td class="num dim">{{ ms(h.own) }}</td><td class="num">{{ percent(h.all, p.samples) }}</td><td class="num dim">{{ ms(h.all) }}</td></tr>
        </tbody>
        <tbody v-else>
          <tr v-for="[frame, line, self, all] in lines" :key="frame + ':' + line" class="link" @click="open(p.frames![frame][1], line)"><td class="cut">{{ relative(p.frames![frame][1]) }}:{{ line }} <span class="dim">{{ p.frames![frame][0] }}</span></td><td class="num">{{ percent(self, p.samples) }}</td><td class="num dim">{{ ms(self) }}</td><td class="num">{{ percent(all, p.samples) }}</td><td class="num dim">{{ ms(all) }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.bmx-python .link { cursor: pointer; }
.bmx-python input[type='number'] { width: 60px; }
</style>
