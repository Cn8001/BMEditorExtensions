import type { Item, Place, ProjectInfo, Workspace } from './api'

// The Solution Explorer's tree, from the backend's items: solution folders,
// projects (CMake targets, a Makefile's project), Visual Studio's filters,
// and files. A project's files are made when it opens, as a solution can
// have tens of thousands.

export interface Node {
  id: string
  label: string
  icon: string
  image?: string // a picture of the extension's, in place of the codicon
  spin?: boolean // the icon turns: work under way
  kind: 'solution' | 'folder' | 'project' | 'filter' | 'file' | 'error'
  path?: string
  detail?: string
  title?: string
  project?: ProjectInfo
  target?: string // the target a project builds, for Build and Set as Startup
  children?: Node[]
  lazy?: () => Node[]
  // deferred is a project whose files the backend reads when it is opened
  // (Unreal Engine's own, tens of thousands of them): see openDeferred.
  deferred?: boolean
  // files are a project's file paths, lower case, to look in before its
  // children are made.
  files?: string
  // place is the row for New, Rename, Delete and Move: a project's, a
  // filter's or a file's.
  place?: Place
}

export interface Row {
  node: Node
  depth: number
  open: boolean
}

export function kids(n: Node): Node[] {
  if (n.lazy) {
    n.children = n.lazy()
    n.lazy = undefined
  }
  return n.children ?? []
}

export function expandable(n: Node): boolean {
  return !!n.lazy || !!n.deferred || !!n.children?.length
}

// openDeferred fills a deferred project with what load answers, a row
// saying it is loading meanwhile; changed is called as the rows change.
export async function openDeferred(n: Node, load: () => Promise<Item[]>, changed: () => void) {
  if (!n.deferred) return
  n.deferred = false
  n.children = [{ id: `${n.id}/loading`, label: 'Loading…', icon: 'loading', spin: true, kind: 'file' }]
  changed()
  try {
    const items = await load()
    n.children = children(items, n.id, n.place?.project)
    n.files = filesOf(items).join('\n')
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err)
    n.children = [{ id: `${n.id}/failed`, label: message, icon: 'warning', kind: 'error', title: message }]
    n.deferred = true
  }
  changed()
}

const fileIcons: Record<string, string> = {
  c: 'file-code',
  cc: 'file-code',
  cpp: 'file-code',
  cxx: 'file-code',
  ixx: 'file-code',
  cppm: 'file-code',
  h: 'file-code',
  hh: 'file-code',
  hpp: 'file-code',
  hxx: 'file-code',
  inl: 'file-code',
  json: 'json',
  md: 'markdown',
  txt: 'file-text',
  cmake: 'settings',
  props: 'settings',
  vcxproj: 'settings',
  sln: 'settings',
  rc: 'file-media',
  ico: 'file-media',
}

// fileImage is the language's own icon for a C or C++ file, as the
// editor's Explorer shows it (bmext.json): the C, the pink C++, and the
// headers' h.
export function fileImage(name: string): string | undefined {
  const ext = name.split('.').pop()!.toLowerCase()
  if (ext === 'c') return 'icon.svg'
  if (ext === 'h') return 'h.svg'
  if (cppHeaders.has(ext)) return 'hpp.svg'
  if (cppExtensions.has(ext)) return 'cpp.svg'
  return undefined
}

const cppExtensions = new Set(['cpp', 'cc', 'cxx', 'c++', 'inl', 'ipp', 'tpp', 'ixx', 'cppm', 'inc'])
const cppHeaders = new Set(['hh', 'hpp', 'hxx', 'h++'])

export function fileIcon(name: string): string {
  if (/^(CMakeLists\.txt|Makefile|GNUmakefile|makefile)$/i.test(name)) return 'settings'
  return fileIcons[name.split('.').pop()!.toLowerCase()] ?? 'file'
}

const collator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true })

function byLabel(a: Node, b: Node) {
  const group = (n: Node) => (n.kind === 'folder' || n.kind === 'filter' ? 0 : n.kind === 'project' || n.kind === 'error' ? 1 : 2)
  return group(a) - group(b) || collator.compare(a.label, b.label)
}

const projectIcons: Record<string, string> = {
  Application: 'terminal',
  StaticLibrary: 'library',
  DynamicLibrary: 'extensions',
  Makefile: 'tools',
  Utility: 'gear',
}

function filesOf(items: Item[] | undefined, out: string[] = []): string[] {
  for (const it of items ?? []) {
    if (it.kind === 'file' && it.path) out.push(it.path.toLowerCase())
    filesOf(it.children, out)
  }
  return out
}

function node(it: Item, parent: string, project?: string): Node {
  const id = `${parent}/${it.kind}:${it.path ?? it.name}`
  switch (it.kind) {
    case 'project': {
      if (it.error) return { id, label: it.name, icon: 'warning', kind: 'error', path: it.path, detail: it.error, title: it.error }
      const p = it.project
      const n: Node = {
        id,
        label: it.name,
        icon: projectIcons[p?.type ?? ''] ?? 'project',
        kind: 'project',
        path: it.path,
        project: p,
        target: p?.id,
        title: [it.name, p?.type, p?.standard, p && !p.built ? 'not built in this configuration' : ''].filter(Boolean).join(' · '),
        files: filesOf(it.children).join('\n'),
        place: { kind: 'project', path: it.path, dir: it.dir, project: it.path },
      }
      if (p && !p.built) n.detail = 'not built'
      if (it.deferred) {
        n.deferred = true
        n.files = ''
        n.title += ' · its files are read when opened'
      } else n.lazy = () => children(it.children, id, it.path)
      return n
    }
    case 'folder':
      return { id, label: it.name, icon: 'folder-library', kind: 'folder', children: children(it.children, id) }
    case 'filter': {
      const place: Place = { kind: 'filter', dir: it.dir, filter: it.filter, linked: it.linked, project }
      // A filter of no folder or filter of its own (External) is no place.
      const n: Node = { id, label: it.name, icon: 'folder', kind: 'filter', children: children(it.children, id, project) }
      if (project && (it.dir || it.filter)) n.place = place
      return n
    }
    default: {
      const n: Node = { id, label: it.name, icon: fileIcon(it.name), image: fileImage(it.name), kind: 'file', path: it.path }
      if (project && it.path) n.place = { kind: 'file', path: it.path, project }
      return n
    }
  }
}

function children(items: Item[] | undefined, parent: string, project?: string): Node[] {
  const out = (items ?? []).map((it) => node(it, parent, project)).sort(byLabel)
  for (const c of out) compact(c)
  return out
}

// compact joins a chain of filters that each hold only the next into one
// row, src/engine/render, as Rider shows them.
function compact(n: Node) {
  while (n.kind === 'filter' && n.children?.length === 1 && n.children[0].kind === 'filter') {
    const next = n.children[0]
    n.label += '/' + next.label
    n.id = next.id
    n.children = next.children
    n.place = next.place
  }
}

const titles: Record<string, string> = { msbuild: 'Solution', cmake: 'CMake', make: 'Makefile', loose: 'Folder' }

// solutionTree is the tree's root: the solution, the CMake project, the
// Makefile or the folder.
export function solutionTree(ws: Workspace): Node {
  const s = ws.solution ?? { name: ws.name, items: [] }
  const projects = countProjects(s.items)
  const root: Node = {
    id: 'root:' + ws.root,
    label: ws.system === 'msbuild' ? `Solution '${s.name}'` : s.name,
    icon: ws.system === 'cmake' ? 'symbol-namespace' : 'repo',
    kind: 'solution',
    path: s.path,
    title: `${titles[ws.system] ?? ws.system} · ${ws.root}`,
    detail: ws.state === 'unconfigured' ? 'not configured' : `${projects} ${ws.system === 'cmake' ? 'target' : 'project'}${projects === 1 ? '' : 's'}`,
  }
  // The solution's own order: projects as the .sln lists them would be
  // harder to find than sorted, as Visual Studio sorts them too.
  root.children = children(s.items, root.id)
  return root
}

function countProjects(items: Item[]): number {
  let n = 0
  for (const it of items) {
    if (it.kind === 'project') n++
    n += countProjects(it.children ?? [])
  }
  return n
}

// pathTo is the ids from root down to a file's node, or null when the tree
// does not have it.
export function pathTo(root: Node, path: string): string[] | null {
  const want = path.toLowerCase()
  const visit = (n: Node, above: string[]): string[] | null => {
    if (n.kind === 'file' && n.path?.toLowerCase() === want) return [...above, n.id]
    if (n.kind === 'project' && n.files !== undefined && !n.files.split('\n').includes(want)) return null
    for (const c of kids(n)) {
      const found = visit(c, [...above, n.id])
      if (found) return found
    }
    return null
  }
  return visit(root, [])
}

// walk makes the visible rows one at a time: open nodes' children, or with
// a filter, the files whose name has it and the nodes above them, open.
export function* walk(root: Node, open: Set<string>, filter: string): Generator<Row> {
  const f = filter.trim().toLowerCase()
  const keep = new Map<Node, boolean>()
  const matches = (n: Node): boolean => {
    if (keep.has(n)) return keep.get(n)!
    // A project not opened yet is looked into by its files' paths first,
    // so only one with a match makes its children.
    if (n.lazy && n.files !== undefined && !n.files.split('\n').some((p) => basenameOf(p).includes(f))) {
      keep.set(n, false)
      return false
    }
    const self = n.kind === 'file' && n.label.toLowerCase().includes(f)
    const any = self || kids(n).some(matches)
    keep.set(n, any)
    return any
  }
  function* visit(n: Node, depth: number): Generator<Row> {
    if (f && !matches(n)) return
    const isOpen = f ? expandable(n) : open.has(n.id)
    yield { node: n, depth, open: isOpen }
    if (isOpen) for (const c of kids(n)) yield* visit(c, depth + 1)
  }
  yield* visit(root, 0)
}

export function rows(root: Node, open: Set<string>, filter: string, limit = Infinity): Row[] {
  const out: Row[] = []
  for (const r of walk(root, open, filter)) {
    if (out.length >= limit) break
    out.push(r)
  }
  return out
}

function basenameOf(path: string): string {
  return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)
}
