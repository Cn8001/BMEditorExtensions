import { api, call, fail, loadWorkspace, openPath, store, take, type Place, type WorkspaceAnswer } from './api'
import { inMain } from './remote'
import type { Node } from './tree'

// The Solution Explorer's New File, New Folder, Rename, Delete and Move:
// the backend does them (internal/fileops) and answers the workspace read
// again; the editor's tabs on what moved or went follow.

interface Moved {
  from: string
  to: string
}

interface Answer {
  answer?: WorkspaceAnswer
  path?: string
  moved?: Moved[] | null
}

function under(path: string, base: string): boolean {
  return path === base || path.startsWith(base + '/') || path.startsWith(base + '\\')
}

async function run(title: string, method: string, params: unknown): Promise<Answer | null> {
  try {
    const a = await call<Answer>(method, params)
    if (a.answer) take(a.answer)
    for (const m of a.moved ?? []) api.session.renamed?.(m.from, m.to)
    return a
  } catch (err) {
    fail(title, err)
    void loadWorkspace() // what was done before it failed shows
    return null
  }
}

// What a row can have done to it.
export function canAdd(n: Node): boolean {
  return !!n.place && n.place.kind !== 'file'
}

export function canRename(n: Node): boolean {
  return !!n.place && n.place.kind !== 'project'
}

export const canDelete = canRename

// canExclude is a file of a Visual Studio project: out of the project, kept
// on disk.
export function canExclude(n: Node): boolean {
  return n.place?.kind === 'file' && /\.vcxproj$/i.test(n.place.project ?? '')
}

// folderWord is what New Folder makes under n: a Visual Studio filter where
// the project keeps its files in filters.
export function folderWord(n: Node): 'Filter' | 'Folder' {
  const p = n.place
  if (!p || !/\.vcxproj$/i.test(p.project ?? '')) return 'Folder'
  return p.filter || (p.kind === 'project' && hasFilters(n)) ? 'Filter' : 'Folder'
}

// hasFilters is whether a project's rows are filters of its own, not its
// folders.
function hasFilters(n: Node): boolean {
  const rows = n.children ?? []
  return rows.some((c) => !!c.place?.filter)
}

export async function newFile(parent: Place, name: string) {
  if (inMain('newFile', parent, name)) return
  const files = store.workspace?.system === 'cmake' && store.workspace.state === 'ready'
  const a = await run('New File', 'newFile', { parent, name })
  if (!a?.path) return
  await openPath(a.path)
  if (files) api.ui.toast('info', `${name} is made`, 'CMake lists a target’s files: add it to CMakeLists.txt to build it and see it here.')
}

export async function newFolder(parent: Place, name: string) {
  if (inMain('newFolder', parent, name)) return
  await run('New Folder', 'newFolder', { parent, name })
}

export async function rename(node: Place, name: string) {
  if (inMain('rename', node, name)) return
  await run('Rename', 'renameNode', { node, name })
}

// remove deletes nodes, or, exclude, takes them out of their project; the
// tabs of what was deleted close.
export async function remove(nodes: Place[], exclude = false) {
  if (inMain('remove', nodes, exclude)) return
  const a = await run(exclude ? 'Exclude From Project' : 'Delete', 'deleteNodes', { nodes, exclude })
  if (!a || exclude) return
  const gone = nodes.map((n) => (n.kind === 'file' ? n.path : n.linked || !n.filter ? n.dir : '')).filter((p): p is string => !!p)
  // As the editor's Explorer does: the file is gone, its changes with it.
  for (const tab of [...api.ide.tabs]) {
    if (!tab.path || !gone.some((p) => under(tab.path, p))) continue
    tab.dirty = false
    await api.session.close?.(tab.id)
  }
}

export async function move(nodes: Place[], target: Place) {
  if (inMain('move', nodes, target)) return
  await run('Move', 'moveNodes', { nodes, target })
}

// canDrop is whether node can go under target: a file or a folder into a
// folder, filter or project, not into itself or where it is.
export function canDrop(node: Node, target: Node): boolean {
  const from = node.place
  const to = target.place
  if (!from || !to || from.kind === 'project' || to.kind === 'file' || node.id === target.id) return false
  if (target.id.startsWith(node.id + '/')) return false // into itself
  if (node.id.slice(0, node.id.lastIndexOf('/')) === target.id) return false // where it is
  const vs = /\.vcxproj$/i
  if ((vs.test(from.project ?? '') || vs.test(to.project ?? '')) && from.project !== to.project) return false
  return true
}

// validName is "" for a name a file or folder can have, else why not.
export function validName(name: string): string {
  if (!name.trim()) return 'A name is needed.'
  if (/[/\\:*?"<>|]/.test(name)) return 'A name has none of / \\ : * ? " < > |'
  if (name === '.' || name === '..' || /[. ]$/.test(name)) return 'A name does not end in a dot or a space.'
  return ''
}
