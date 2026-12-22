<script setup lang="ts">
import { computed } from 'vue'
import { pack, reveal, stop, store } from './api'

const p = store.pack
const platforms = computed(() => [...new Set([store.project!.platform, 'Win64', 'Linux', 'LinuxArm64', 'Mac', 'Android', 'IOS', p.platform])].filter(Boolean))
const configurations = ['Debug', 'DebugGame', 'Development', 'Test', 'Shipping']
const targets = computed(() => store.project!.targets.filter((t) => t.type !== 'Editor' && t.type !== 'Program'))
const checks = [
  { key: 'pak', label: 'Pak files', title: 'Pack the content into compressed .pak and I/O store files' },
  { key: 'prereqs', label: 'Prerequisites installer', title: 'Put the installer of what the game needs beside it' },
  { key: 'clean', label: 'Clean first', title: 'Build and cook everything again' },
  { key: 'distribution', label: 'For distribution', title: 'As a store takes it' },
  { key: 'noDebugInfo', label: 'Without debug symbols', title: 'Smaller, but a crash or an attached debugger shows no source' },
  { key: 'skipEditor', label: 'Use the editor as it is built', title: 'Do not build the Unreal Editor first; needed while it is open' },
] as const
</script>

<template>
  <form @submit.prevent="pack">
    <div class="fields">
      <label>Platform<select v-model="p.platform"><option v-for="x in platforms" :key="x">{{ x }}</option></select></label>
      <label>Configuration<select v-model="p.configuration"><option v-for="x in configurations" :key="x">{{ x }}</option></select></label>
      <label v-if="targets.length > 1">Target<select v-model="p.target"><option value="">The project's default</option><option v-for="t in targets" :key="t.name" :value="t.name">{{ t.name }} ({{ t.type }})</option></select></label>
      <label>Output folder<input v-model="p.output" placeholder="Saved/Packaged" spellcheck="false" /></label>
      <label>Maps<input v-model="p.maps" placeholder="the project's; or Main, Arena" spellcheck="false" /></label>
      <label>More arguments<input v-model="p.extra" placeholder="-server -nocompile" spellcheck="false" /></label>
    </div>
    <div class="checks">
      <label v-for="c in checks" :key="c.key" :title="c.title"><input v-model="p[c.key]" type="checkbox" />{{ c.label }}</label>
    </div>
    <div class="go">
      <button v-if="store.job" type="button" class="primary" @click="stop()"><i class="codicon codicon-debug-stop" />Stop</button>
      <button v-else type="submit" class="primary" :disabled="!store.project!.engine"><i class="codicon codicon-package" />Package</button>
      <button type="button" @click="reveal()"><i class="codicon codicon-folder-opened" />Open Folder</button>
      <small v-if="!store.project!.engine">The project's engine was not found: set its folder in Settings.</small>
      <small v-else-if="store.job">{{ store.job === 'package' ? 'Packaging' : 'Generating the project files' }}, see Output…</small>
      <small v-else-if="store.packaged">Packaged.</small>
    </div>
  </form>
</template>
