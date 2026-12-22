<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { open, output, places, relative, store } from './api'
import { collectTests, debugTests, idle, runTests } from './jobs'
import LogView from './LogView.vue'
import { groups, nameOf, outcomeOf, tests, type Outcome } from './tests'

const closed = reactive(new Set<string>())
const picked = ref('')
const failedOnly = ref(false)

const list = computed(() => groups().map((g) => ({ ...g, shown: failedOnly.value ? g.tests.filter((t) => t.outcome === 'failed') : g.tests })).filter((g) => g.shown.length))
const count = computed(() => {
  const n = { passed: 0, failed: 0, skipped: 0, all: tests.all.size }
  for (const t of tests.all.values()) if (t.outcome && t.outcome !== 'running') n[t.outcome]++
  return n
})
const test = computed(() => tests.all.get(picked.value))
const failed = computed(() => [...tests.all.values()].filter((t) => t.outcome === 'failed').map((t) => t.id))
const icon = (o?: Outcome) => ({ running: 'loading codicon-modifier-spin', passed: 'pass-filled good', failed: 'error bad', skipped: 'circle-slash dim' })[o ?? ''] ?? 'circle-large-outline dim'

onMounted(() => {
  if (!tests.collected && idle() && store.project?.interpreter && store.project.framework) void collectTests()
})
</script>

<template>
  <div>
    <div class="bar">
      <button :disabled="!idle()" @click="runTests()"><i class="codicon codicon-run-all good" />Run all</button>
      <button :disabled="!idle() || !failed.length" @click="runTests(failed)"><i class="codicon codicon-debug-rerun" />Run failed</button>
      <button :disabled="!idle()" @click="debugTests()"><i class="codicon codicon-debug-alt" />Debug all</button>
      <button :disabled="!idle()" title="Find the tests again" @click="collectTests()"><i class="codicon codicon-refresh" /></button>
      <button :class="{ on: failedOnly }" @click="failedOnly = !failedOnly">Failed only</button>
      <span class="grow" />
      <span v-if="count.passed" class="good">{{ count.passed }} passed</span>
      <span v-if="count.failed" class="bad">{{ count.failed }} failed</span>
      <span v-if="count.skipped" class="dim">{{ count.skipped }} skipped</span>
      <span class="dim">{{ count.all }} tests, {{ store.project!.framework || 'no framework' }}</span>
    </div>
    <div class="split">
      <div class="scroll tree">
        <div v-for="b in tests.broken" :key="b.id" class="row" @click="picked = b.id"><i class="codicon codicon-warning warn" />{{ b.id }}<span class="dim">does not load</span></div>
        <p v-if="!list.length && !tests.broken.length" class="empty">{{ store.running ? 'Looking for tests…' : failedOnly ? 'No test failed.' : 'No tests found. Tests are functions named test_… in files named test_….py.' }}</p>
        <template v-for="g in list" :key="g.file">
          <div class="row" @click="closed.has(g.file) ? closed.delete(g.file) : closed.add(g.file)">
            <i class="codicon" :class="closed.has(g.file) ? 'codicon-chevron-right' : 'codicon-chevron-down'" /><i class="codicon" :class="'codicon-' + icon(outcomeOf(g.tests))" />{{ relative(g.file) }}
            <span class="acts"><button title="Run" :disabled="!idle()" @click.stop="runTests([g.file])"><i class="codicon codicon-play" /></button><button title="Debug" :disabled="!idle()" @click.stop="debugTests([g.file])"><i class="codicon codicon-debug-alt" /></button></span>
          </div>
          <template v-if="!closed.has(g.file)">
            <div v-for="t in g.shown" :key="t.id" class="row leaf" :class="{ on: t.id === picked }" @click="picked = t.id" @dblclick="open(t.file, t.at || t.line)">
              <i class="codicon" :class="'codicon-' + icon(t.outcome)" />{{ nameOf(t.id) }}<span v-if="t.seconds" class="dim">{{ t.seconds < 0.01 ? '<10 ms' : (t.seconds * 1000).toFixed(0) + ' ms' }}</span>
              <span class="acts"><button title="Run" :disabled="!idle()" @click.stop="runTests([t.id])"><i class="codicon codicon-play" /></button><button title="Debug" :disabled="!idle()" @click.stop="debugTests([t.id])"><i class="codicon codicon-debug-alt" /></button><button title="Open" @click.stop="open(t.file, t.at || t.line)"><i class="codicon codicon-go-to-file" /></button></span>
            </div>
          </template>
        </template>
      </div>
      <div v-if="test?.text || test?.message || tests.broken.some((b) => b.id === picked)" class="log">
        <div v-for="(l, n) in (test?.text || test?.message || tests.broken.find((b) => b.id === picked)?.text || '').split('\n')" :key="n"><template v-for="(p, i) in places(l)" :key="i"><a v-if="p.file" @click="open(p.file, p.line)">{{ p.text }}</a><template v-else>{{ p.text }}</template></template></div>
      </div>
      <LogView v-else :log="output" />
    </div>
  </div>
</template>

<style scoped>
.bmx-python .split { flex: 1; min-height: 0; display: flex; }
.bmx-python .tree { flex: 0 0 42%; border-right: 1px solid var(--border); padding: 4px 0; }
.bmx-python .row { display: flex; align-items: center; gap: 6px; height: 22px; padding: 0 8px; cursor: pointer; white-space: nowrap; }
.bmx-python .row:hover { background: var(--bg-hover); }
.bmx-python .row.on { background: var(--bg-active); }
.bmx-python .leaf { padding-left: 34px; }
.bmx-python .acts { margin-left: auto; display: none; }
.bmx-python .row:hover .acts { display: flex; }
.bmx-python .acts button { padding: 1px 4px; }
</style>
