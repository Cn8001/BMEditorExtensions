<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, dock, jobOutput, openWindow, store, type View } from './api'
import { job, stop, stopJob } from './jobs'
import { answer } from './remote'
import { outcomeOf, tests } from './tests'
import ConfigurationsTab from './ConfigurationsTab.vue'
import EnvironmentsTab from './EnvironmentsTab.vue'
import MoreTab from './MoreTab.vue'
import PackagesTab from './PackagesTab.vue'
import ProfileTab from './ProfileTab.vue'
import RunTab from './RunTab.vue'
import TestsTab from './TestsTab.vue'

// Three tabs for every day. The other views open from More, and have a way
// back to it.
const tabs: { id: View; label: string; icon: string }[] = [
  { id: 'run', label: 'Run', icon: 'play' },
  { id: 'packages', label: 'Packages', icon: 'package' },
  { id: 'tests', label: 'Tests', icon: 'beaker' },
  { id: 'more', label: 'More', icon: 'ellipsis' },
]
const views: Record<View, object> = { run: RunTab, packages: PackagesTab, tests: TestsTab, more: MoreTab, configurations: ConfigurationsTab, environments: EnvironmentsTab, profile: ProfileTab }
const under: Partial<Record<View, string>> = { configurations: 'Run options', environments: 'Python versions', profile: 'Speed and memory' }
const tab = computed(() => (under[store.view] ? 'more' : store.view))
const text = ref('')
watch(() => store.question, (q) => (text.value = q?.input?.value ?? ''), { immediate: true })
const reply = (id: string) => answer(store.question?.input ? text.value : id)
const failed = computed(() => outcomeOf([...tests.all.values()]) === 'failed')
function setUp() {
  store.view = 'packages'
  void job('sync')
}
// What the job says last, such as the package it downloads.
const last = computed(() => {
  for (let i = jobOutput.lines.length - 1; i >= 0; i--) if (jobOutput.lines[i].text.trim()) return jobOutput.lines[i].text.trim()
  return ''
})
function showJob() {
  store.jobLog = true
  store.view = 'packages'
}
const python = computed(() => store.project?.interpreter)
</script>

<template>
  <div class="bmx-python">
    <nav class="tabs" role="tablist">
      <button v-for="t in tabs" :key="t.id" role="tab" :aria-selected="t.id === tab" :class="{ on: t.id === tab }" @click="store.view = t.id">
        <i class="codicon" :class="'codicon-' + t.icon" />{{ t.label }}<i v-if="t.id === 'tests' && failed" class="codicon codicon-error bad" />
      </button>
      <span v-if="under[store.view]" class="dim">› {{ under[store.view] }}</span>
      <span class="grow" />
      <span v-if="store.running" class="busy"><i class="codicon codicon-loading codicon-modifier-spin" />{{ store.title }}</span>
      <button v-if="store.running" title="Stop" @click="stop()"><i class="codicon codicon-debug-stop bad" />Stop</button>
      <button v-if="python" class="python" :title="`${python.path}\nClick to use another`" @click="store.view = 'environments'">Python {{ python.version }}<span v-if="python.local" class="dim">{{ python.prefix.split(/[\\/]/).pop() }}</span></button>
      <button v-if="api.ui.inPopup" class="place" title="Close this window and keep Python in the editor's bottom panel" @click="dock(store.view)"><i class="codicon codicon-layout-panel" />Keep at the bottom</button>
      <button v-else-if="api.ui.openPopup" class="place" title="Take Python out of the bottom panel, into a window of its own" @click="openWindow()"><i class="codicon codicon-link-external" />Open in a window</button>
    </nav>
    <div v-if="store.job || store.jobDone" class="notice job" role="status">
      <i class="codicon" :class="store.job ? 'codicon-loading codicon-modifier-spin' : store.jobError ? 'codicon-error bad' : 'codicon-pass-filled good'" />
      <b>{{ store.job || store.jobDone }}</b>
      <span class="last dim">{{ store.job ? last : store.jobError ? store.jobError : 'Done' }}</span>
      <button v-if="store.view !== 'packages' || !store.jobLog" @click="showJob">Show log</button>
      <button v-if="store.job" @click="stopJob()"><i class="codicon codicon-debug-stop bad" />Stop</button>
      <button v-else title="Close" @click="store.jobDone = ''"><i class="codicon codicon-close" /></button>
    </div>
    <form v-if="store.question && api.ui.inPopup" class="notice" @submit.prevent="reply(store.question.actions[0].id)" @keydown.esc="answer(null)">
      <i class="codicon codicon-question" />
      <span class="grow"><b>{{ store.question.title }}</b> {{ store.question.message.join(' ') }}</span>
      <input v-if="store.question.input" v-model="text" autofocus :aria-label="store.question.title" :placeholder="store.question.input.placeholder" spellcheck="false" size="32" />
      <button v-for="a in store.question.actions" :key="a.id" type="button" :class="{ primary: a.primary }" @click="reply(a.id)">{{ a.label }}</button>
      <button type="button" @click="answer(null)">Cancel</button>
    </form>
    <div v-if="store.notice && api.ui.inPopup" class="notice" role="status">
      <i class="codicon" :class="store.notice.bad ? 'codicon-error bad' : 'codicon-info'" />
      <span class="grow"><b>{{ store.notice.title }}</b> {{ store.notice.text }}</span>
      <button title="Close" @click="store.notice = null"><i class="codicon codicon-close" /></button>
    </div>
    <p v-if="!store.project" class="empty">Open a folder with Python files.</p>
    <div v-if="store.project?.setup && !store.job" class="notice">
      <i class="codicon codicon-warning warn" />
      <span class="grow">This project’s packages are not installed yet.</span>
      <button class="primary" title="uv sync: creates .venv and installs what uv.lock lists" @click="setUp">Set up</button>
    </div>
    <component :is="views[store.view]" v-if="store.project" class="view" />
  </div>
</template>

<style>
.bmx-python {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  font-size: 12px;
  color: var(--text);
}
.bmx-python .tabs,
.bmx-python .bar {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  border-bottom: 1px solid var(--border);
}
.bmx-python .bar { gap: 6px; }
.bmx-python .grow { flex: 1; }
.bmx-python .view { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.bmx-python button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border-radius: 4px;
  color: var(--text-dim);
  white-space: nowrap;
}
.bmx-python button:hover:not(:disabled) { background: var(--bg-hover); color: var(--text); }
.bmx-python button:focus-visible { outline: 1px solid var(--accent); }
.bmx-python button:disabled { opacity: 0.45; }
.bmx-python button.on { background: var(--bg-active); color: var(--accent); }
.bmx-python button.primary { background: var(--accent); color: var(--accent-ink); }
.bmx-python button.primary:hover:not(:disabled) { background: var(--accent-hover); color: var(--accent-ink); }
.bmx-python .codicon { font-size: 13px; }
.bmx-python .busy { display: inline-flex; align-items: center; gap: 5px; color: var(--text-dim); }
.bmx-python .dim { color: var(--text-faint); }
.bmx-python .bad { color: var(--error); }
.bmx-python .good { color: var(--success); }
.bmx-python .warn { color: var(--warning); }
.bmx-python .empty { padding: 14px; color: var(--text-dim); line-height: 1.6; }
.bmx-python .scroll { flex: 1; min-height: 0; overflow: auto; }
.bmx-python input:not([type='checkbox']),
.bmx-python select,
.bmx-python textarea {
  min-width: 0;
  padding: 3px 7px;
  color: var(--text);
  background: var(--bg);
  border: 1px solid var(--border-strong);
  border-radius: 4px;
  font: inherit;
}
.bmx-python input:focus,
.bmx-python select:focus,
.bmx-python textarea:focus { outline: none; border-color: var(--accent); }
.bmx-python table { width: 100%; border-collapse: collapse; }
.bmx-python th {
  position: sticky;
  top: 0;
  z-index: 1;
  padding: 4px 8px;
  text-align: left;
  font-weight: 500;
  color: var(--text-faint);
  background: var(--bg-side);
}
.bmx-python td { padding: 2px 8px; border-top: 1px solid var(--border); }
.bmx-python tr:hover td { background: var(--bg-hover); }
.bmx-python .num { text-align: right; font-variant-numeric: tabular-nums; }
.bmx-python .cut { max-width: 0; width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bmx-python .notice {
  display: flex;
  flex: none;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  background: var(--accent-dim);
  border-bottom: 1px solid var(--border);
}
.bmx-python .place { margin-left: 8px; border: 1px solid var(--border-strong); }
.bmx-python .job .last { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bmx-python .log {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 6px 10px;
  font-family: var(--font-mono);
  line-height: 1.5;
  user-select: text;
}
.bmx-python .log div { white-space: pre-wrap; overflow-wrap: anywhere; min-height: 1.5em; }
.bmx-python .log .stderr { color: var(--error); }
.bmx-python .log .info { color: var(--text-faint); }
.bmx-python .log a { color: inherit; text-decoration: underline; text-underline-offset: 2px; cursor: pointer; }
.bmx-python .log a:hover { color: var(--accent); }
</style>
