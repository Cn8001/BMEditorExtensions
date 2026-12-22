<script setup lang="ts">
import { ref } from 'vue'
import { call, fail, output, store } from './api'
import { debug, idle, profile, run, select } from './jobs'
import LogView from './LogView.vue'

const text = ref('')

async function send(end = false) {
  const line = text.value
  text.value = ''
  try {
    await call('input', { text: end ? '' : line + '\n', end })
    if (!end) output.add('info', line + '\n')
  } catch (err) {
    fail('Input', err)
  }
}
</script>

<template>
  <div>
    <div class="bar">
      <select :value="store.project!.selected" aria-label="Run configuration" @change="select(($event.target as HTMLSelectElement).value)">
        <option v-for="c in store.project!.configurations" :key="c.name" :value="c.name">{{ c.name }}</option>
      </select>
      <button :disabled="!idle()" @click="run()"><i class="codicon codicon-play good" />Run</button>
      <button :disabled="!idle()" @click="debug()"><i class="codicon codicon-debug-alt" />Debug</button>
      <button :disabled="!idle()" @click="profile('cpu')"><i class="codicon codicon-flame" />Profile time</button>
      <button :disabled="!idle()" @click="profile('mem')"><i class="codicon codicon-graph" />Profile memory</button>
      <span class="grow" />
      <button title="Clear" @click="output.clear()"><i class="codicon codicon-clear-all" /></button>
    </div>
    <p v-if="!output.lines.length" class="empty">Run shows the program's output here. Lines of a traceback open their file.</p>
    <LogView v-else :log="output" />
    <form v-if="store.running === 'run' || store.running === 'profile'" class="bar" @submit.prevent="send()">
      <span class="dim">Input</span>
      <input v-model="text" class="grow" aria-label="Input for the program" placeholder="Type for input(), then Enter" spellcheck="false" />
      <button type="button" title="End the input (Ctrl+D)" @click="send(true)">End</button>
    </form>
  </div>
</template>
