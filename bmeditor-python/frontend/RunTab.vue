<script setup lang="ts">
import { ref } from 'vue'
import { call, fail, output, store } from './api'
import { debug, idle, labelOf, run, select, selectedName } from './jobs'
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
      <button class="primary" :disabled="!idle()" title="Ctrl+F5" @click="run()"><i class="codicon codicon-play" />Run {{ selectedName() }}</button>
      <button :disabled="!idle()" title="Run and stop at breakpoints (F5)" @click="debug()"><i class="codicon codicon-debug-alt" />Debug</button>
      <select v-if="store.project!.configurations.length > 1" :value="store.project!.selected" aria-label="What to run" title="What to run" @change="select(($event.target as HTMLSelectElement).value)">
        <option v-for="c in store.project!.configurations" :key="c.name" :value="c.name">{{ labelOf(c) }}</option>
      </select>
      <span class="grow" />
      <button v-if="output.lines.length" title="Clear" @click="output.clear()"><i class="codicon codicon-clear-all" /></button>
    </div>
    <p v-if="!output.lines.length" class="empty">What your program prints shows here. If it stops with an error, click the file name in it to go to the line.</p>
    <LogView v-else :log="output" />
    <form v-if="store.running === 'run' || store.running === 'profile'" class="bar" @submit.prevent="send()">
      <span class="dim">Your answer</span>
      <input v-model="text" class="grow" aria-label="Input for the program" placeholder="When the program asks something, type here and press Enter" title="Ctrl+D ends the input" @keydown.ctrl.d.prevent="send(true)" spellcheck="false" />
    </form>
  </div>
</template>
