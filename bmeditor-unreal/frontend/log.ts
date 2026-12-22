import { ref, shallowRef } from 'vue'
import { api, call, fail } from './api'

// The project's log, followed as Unreal writes it.

export interface Line {
  id: number
  text: string
  category: string
  level: 'error' | 'warning' | 'log'
}

const KEEP = 5000
export const lines = shallowRef<Line[]>([])
export const path = ref('')
let next = 0
let following = false

// [2026.12.22-07.48.55:123][  0]LogTemp: Warning: text
const shape = /^(?:\[[^\]]*\]\[[^\]]*\])?(\w+): (?:(Fatal|Error|Warning|Display|Verbose|VeryVerbose): )?/

export function parse(text: string): Omit<Line, 'id'> {
  const m = shape.exec(text)
  const level = m?.[2] === 'Error' || m?.[2] === 'Fatal' ? 'error' : m?.[2] === 'Warning' ? 'warning' : 'log'
  return { text, category: m?.[1] ?? '', level }
}

export function clearLog() {
  lines.value = []
}

export function listenLog() {
  api.on('unreal/log', (p: { lines: string[] | null; fresh: boolean }) => {
    const old = p.fresh ? [] : lines.value
    lines.value = [...old, ...(p.lines ?? []).map((text) => ({ id: next++, ...parse(text) }))].slice(-KEEP)
  })
}

export async function followLog() {
  if (following) return
  following = true
  try {
    path.value = await call<string>('log.follow')
  } catch (err) {
    following = false
    fail('Follow the log', err)
  }
}
