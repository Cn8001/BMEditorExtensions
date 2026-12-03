<script setup lang="ts">
import { computed, ref } from 'vue'
import { basename, type Item } from './api'

// The selected project's properties, read only, as Visual Studio's
// Properties window shows them under the Solution Explorer: what the
// project system read, so a wrong include folder is seen at a glance.
const props = defineProps<{ item: Item }>()
const folded = ref(false)

const rows = computed(() => {
  const p = props.item.project
  if (!p) return []
  const out: [string, string | string[]][] = [
    ['Name', props.item.name],
    ['Type', p.type ?? ''],
    ['Language standard', p.standard ?? ''],
    ['Toolset', p.toolset ?? ''],
    ['Output', p.output ?? ''],
    ['Built in this configuration', p.built ? 'Yes' : 'No'],
    ['Project file', props.item.path ? basename(props.item.path) : ''],
    ['References', p.references ?? []],
    ['Preprocessor definitions', p.defines ?? []],
    ['Include directories', p.includeDirs ?? []],
  ]
  return out.filter(([, v]) => (Array.isArray(v) ? v.length > 0 : v !== ''))
})
</script>

<template>
  <section class="bmx-c bmx-c-properties" :class="{ folded }">
    <button class="head" @click="folded = !folded">
      <i class="codicon" :class="folded ? 'codicon-chevron-right' : 'codicon-chevron-down'" />
      Properties
    </button>
    <dl v-if="!folded" class="body">
      <template v-for="[name, value] in rows" :key="name">
        <dt>{{ name }}</dt>
        <dd v-if="Array.isArray(value)">
          <div v-for="v in value" :key="v" :title="v">{{ v }}</div>
        </dd>
        <dd v-else :title="value">{{ value }}</dd>
      </template>
    </dl>
  </section>
</template>

<style scoped>
.bmx-c-properties {
  display: flex;
  flex-direction: column;
  max-height: 45%;
  min-height: 0;
  border-top: 1px solid var(--border);
}
.bmx-c-properties.folded {
  flex: none;
}
.bmx-c-properties .head {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: none;
  padding: 5px 8px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-dim);
  text-align: left;
}
.bmx-c-properties .head:hover {
  color: var(--text);
}
.bmx-c-properties .body {
  display: grid;
  grid-template-columns: minmax(90px, 40%) 1fr;
  gap: 3px 8px;
  margin: 0;
  padding: 2px 10px 8px;
  overflow: auto;
  font-size: 12px;
}
.bmx-c-properties dt {
  color: var(--text-dim);
}
.bmx-c-properties dd {
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
