import { api, call, dirname, fail, loadSolution, openPath, store } from './api'
import { inMain } from './remote'
import type { Node } from './tree'

// The Solution Explorer's New File, New Folder, Rename, Delete and Move: the
// backend does them (internal/unity/files.go), an asset's .meta going along,
// and the editor's tabs on what moved or went follow.

interface Done {
  path: string
  warning?: string
}

// under says whether path is base or inside it.
export function under(path: string, base: string): boolean {
  return path === base || path.startsWith(base + '/') || path.startsWith(base + '\\')
}

// run calls the backend, says a warning it answers, and reads the solution
// again, whatever happened: what was done before a failure shows too. It
// answers null when the call failed.
async function run(title: string, method: string, params: unknown, warned: string): Promise<Done | null> {
  try {
    const r = (await call<Done | null>(method, params)) ?? { path: '' }
    if (r.warning) api.ui.toast('info', warned, r.warning)
    return r
  } catch (err) {
    fail(title, err)
    return null
  } finally {
    void loadSolution()
  }
}

// placeOf is the file or folder a row stands for on disk.
export function placeOf(n: Node): string {
  return (n.kind === 'file' ? n.path : n.dir) ?? ''
}

// What a row can have done to it: New in a row with a folder, Rename and
// Delete on a file or a folder of a project.
export function canAdd(n: Node): boolean {
  return !!n.dir
}

export function canRename(n: Node): boolean {
  return (n.kind === 'file' && !!n.path) || (n.kind === 'folder' && !!n.dir)
}

export const canDelete = canRename

// nameOf is the name a rename starts from: a row of folders joined into one,
// Scripts/Gameplay, renames the last.
export function nameOf(n: Node): string {
  return n.label.split('/').pop()!
}

// canDrop is whether node can go into target's folder: a file or a folder
// into a folder, project or solution of the open folder, not into itself or
// where it is.
export function canDrop(node: Node, target: Node): boolean {
  const from = placeOf(node)
  const to = target.dir
  const root = store.workspace?.root
  if (!canRename(node) || !from || !to || !root || target.kind === 'file') return false
  if (!under(to, root) || !under(from, root)) return false
  if (dirname(from) === to) return false // where it is
  if (node.kind === 'folder' && under(to, from)) return false // into itself
  return true
}

// moveTabs moves the tabs on from, and on its .meta, to where it went.
export function moveTabs(from: string, to: string) {
  if (inMain('moveTabs', from, to)) return
  api.session.renamed?.(from, to)
  api.session.renamed?.(from + '.meta', to + '.meta')
}

export async function newFile(dir: string, name: string) {
  const r = await run('New File', 'asset.newFile', { dir, name }, 'File created')
  if (r?.path) await openPath(r.path)
}

export async function newFolder(dir: string, name: string) {
  await run('New Folder', 'asset.newFolder', { dir, name }, 'Folder created')
}

export async function rename(n: Node, name: string) {
  const from = placeOf(n)
  const r = await run('Rename', 'asset.rename', { path: from, name }, 'Renamed')
  if (!r?.path) return
  // An editor without renamed opens the file at its new name instead, as
  // before.
  if (api.session.renamed) moveTabs(from, r.path)
  else if (n.kind === 'file') void openPath(r.path)
}

export async function move(n: Node, target: Node) {
  const from = placeOf(n)
  const r = await run('Move', 'asset.move', { path: from, dir: target.dir }, 'Moved')
  if (r?.path) moveTabs(from, r.path)
}

// remove deletes a file or folder with its .meta; the tabs on what was
// deleted close.
export async function remove(n: Node) {
  const path = placeOf(n)
  if (await run('Delete', 'asset.delete', { path }, 'Deleted')) await closeTabs(path)
}

export async function closeTabs(path: string) {
  if (inMain('closeTabs', path)) return
  // As the editor's Explorer does: the file is gone, its changes with it.
  for (const tab of [...api.ide.tabs]) {
    if (!tab.path || !(under(tab.path, path) || tab.path === path + '.meta')) continue
    tab.dirty = false
    await api.session.close?.(tab.id)
  }
}

// validName is "" for a name a file or folder can have, else why not.
export function validName(name: string): string {
  if (!name.trim()) return 'A name is needed.'
  if (/[/\\:*?"<>|]/.test(name)) return 'A name has none of / \\ : * ? " < > |'
  if (name === '.' || name === '..' || /[. ]$/.test(name)) return 'A name does not end in a dot or a space.'
  return ''
}
