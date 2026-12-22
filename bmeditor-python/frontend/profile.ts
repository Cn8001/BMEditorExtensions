import { shallowReactive } from 'vue'

// A profile as internal/prof makes it, and what the Profile tab shows.

export interface Profile {
  kind: 'cpu' | 'mem'
  title: string
  seconds: number
  stopped: boolean
  rate?: number
  samples?: number
  threads?: number
  frames?: [name: string, file: string, line: number][]
  nodes?: [parent: number, frame: number, own: number][]
  lines?: [frame: number, line: number, own: number, all: number][]
  peak?: number
  end?: number
  atPeak?: [file: string, line: number, bytes: number, blocks: number][]
  atEnd?: [file: string, line: number, bytes: number, blocks: number][]
}

export const profiles = shallowReactive({ current: null as Profile | null })

export interface Block {
  node: number
  frame: number
  depth: number
  from: number // samples from the left
  size: number
}

// layout places each call under its caller, as wide as the samples in it
// and in what it called. A parent always comes before its children.
export function layout(p: Profile): { blocks: Block[]; total: number; depth: number } {
  const nodes = p.nodes ?? []
  const size = nodes.map((n) => n[2])
  for (let i = nodes.length - 1; i >= 0; i--) if (nodes[i][0] >= 0) size[nodes[i][0]] += size[i]
  const children = new Map<number, number[]>()
  nodes.forEach((n, i) => {
    const list = children.get(n[0])
    if (list) list.push(i)
    else children.set(n[0], [i])
  })
  const blocks: Block[] = []
  let depth = 0
  const todo: [number, number, number][] = []
  const place = (parent: number, from: number, level: number) => {
    for (const i of (children.get(parent) ?? []).sort((a, b) => size[b] - size[a])) {
      todo.push([i, from, level])
      from += size[i]
    }
    return from
  }
  const total = place(-1, 0, 0)
  while (todo.length) {
    const [i, from, level] = todo.pop()!
    blocks.push({ node: i, frame: nodes[i][1], depth: level, from, size: size[i] })
    depth = Math.max(depth, level + 1)
    place(i, from, level + 1)
  }
  return { blocks, total, depth }
}

export interface Hot {
  frame: number
  own: number
  all: number
}

// functions are the profile's functions by the time spent in them. One
// that calls itself counts once a stack.
export function functions(p: Profile): Hot[] {
  const nodes = p.nodes ?? []
  const size = nodes.map((n) => n[2])
  for (let i = nodes.length - 1; i >= 0; i--) if (nodes[i][0] >= 0) size[nodes[i][0]] += size[i]
  const out = new Map<number, Hot>()
  nodes.forEach(([parent, frame, own], i) => {
    const h = out.get(frame) ?? { frame, own: 0, all: 0 }
    h.own += own
    let up = parent
    while (up >= 0 && nodes[up][1] !== frame) up = nodes[up][0]
    if (up < 0) h.all += size[i]
    out.set(frame, h)
  })
  return [...out.values()].sort((a, b) => b.own - a.own || b.all - a.all)
}

export function bytes(n: number): string {
  for (const unit of ['B', 'KB', 'MB']) {
    if (Math.abs(n) < 1024) return `${unit === 'B' ? n : n.toFixed(1)} ${unit}`
    n /= 1024
  }
  return `${n.toFixed(2)} GB`
}

export const percent = (n: number, of: number) => (of ? `${((100 * n) / of).toFixed(1)}%` : '')

export const isLibrary = (file: string) => !file || file.startsWith('<') || /[\\/](site-packages|dist-packages|lib[\\/]python3[^\\/]*)[\\/]/i.test(file) || /[\\/]Python3?\d*[\\/]Lib[\\/]/i.test(file)

// hotLines are a file's lines with their cost, for the notes in the editor.
export function hotLines(p: Profile, path: string): Map<number, { text: string; share: number }> {
  const same = (s: string) => s.replace(/\\/g, '/').toLowerCase()
  const out = new Map<number, { text: string; share: number }>()
  if (p.kind === 'mem') {
    for (const [file, line, size] of p.atPeak ?? []) if (same(file) === same(path)) out.set(line, { text: bytes(size), share: size / Math.max(1, p.peak ?? 1) })
    return out
  }
  const counts = new Map<number, number>()
  for (const [frame, line, , all] of p.lines ?? []) if (same(p.frames![frame][1]) === same(path)) counts.set(line, (counts.get(line) ?? 0) + all)
  for (const [line, n] of counts) {
    const share = n / Math.max(1, p.samples ?? 1)
    if (share >= 0.005) out.set(line, { text: `${(share * 100).toFixed(1)}%  ${(p.seconds * share * 1000).toFixed(0)} ms`, share })
  }
  return out
}
