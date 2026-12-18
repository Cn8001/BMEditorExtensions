import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { markRaw } from 'vue'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { setApi, store } from './api'
import { canAdd, canDrop, canRename, validName } from './fileops'
import SolutionPanel from './SolutionPanel.vue'
import { fake, solution, tab, type Fake } from './test/fake'
import { kids, solutionTree, type Node } from './tree'

let f: Fake
let w: VueWrapper | undefined
const done = (path = '') => () => ({ path })

beforeEach(() => {
  f = fake([tab('/w/Assets/Scripts/Player.cs'), tab('/w/Assets/Scripts/AI/Enemy.cs'), tab('/w/Assets/Scripts/AI/Enemy.cs.meta')])
  f.answers.solution = () => solution()
  setApi(f.api)
  store.workspace = { root: '/w', kind: 'unity', unityVersion: '6000.0.1f1', packages: [] }
  store.solutions = ['/w/Game.sln']
  store.solutionPath = '/w/Game.sln'
  store.solution = markRaw(solution())
  store.ui.newScriptDir = ''
})

afterEach(() => {
  w?.unmount()
  w = undefined
})

async function mountOpen() {
  w = mount(SolutionPanel, { props: { side: true }, attachTo: document.body })
  await flushPromises()
  const vm = w.vm as unknown as { open: Set<string>; rows: { node: Node }[] }
  // Open everything down to the files.
  for (let i = 0; i < 6; i++) {
    for (const r of vm.rows) vm.open.add(r.node.id)
    await flushPromises()
  }
  return w
}

function row(w: VueWrapper, label: string) {
  const r = w.findAll('.row').find((x) => x.find('.label').text() === label)
  if (!r) throw new Error(`no row ${label}: ${w.findAll('.row .label').map((x) => x.text())}`)
  return r
}

async function menuOf(w: VueWrapper, label: string) {
  await row(w, label).trigger('contextmenu', { clientX: 10, clientY: 10 })
  return w.findAll('.menu button')
}

async function choose(w: VueWrapper, label: string, entry: string) {
  const b = (await menuOf(w, label)).find((x) => x.text().startsWith(entry))
  if (!b) throw new Error(`no ${entry} on ${label}`)
  await b.trigger('click')
  await flushPromises()
}

function params(method: string) {
  return f.calls.find((c) => c.method === method)?.params
}

describe('Solution Explorer file operations', () => {
  it('offers New File, New Folder, Rename and Delete with their keys', async () => {
    // Arrange
    const w = await mountOpen()

    // Act
    const folder = (await menuOf(w, 'Scripts')).map((b) => b.text())
    const file = (await menuOf(w, 'Player.cs')).map((b) => b.text())
    const project = (await menuOf(w, 'Assembly-CSharp')).map((b) => b.text())

    // Assert
    expect(folder).toEqual(expect.arrayContaining(['New Script…', 'New File…', 'New Folder…', 'Rename…F2', 'DeleteDel']))
    expect(file).toEqual(expect.arrayContaining(['Rename…F2', 'DeleteDel']))
    expect(project).toEqual(expect.arrayContaining(['New Script…', 'New File…', 'New Folder…']))
    expect(project.some((x) => x.startsWith('Rename') || x.startsWith('Delete'))).toBe(false)
  })

  it('asks for a new folder’s name in the editor’s box', async () => {
    // Arrange
    const asked: { title: string }[] = []
    f.api.ui.prompt = async (spec) => (asked.push(spec), 'Enemies')
    f.answers['asset.newFolder'] = done('/w/Assets/Scripts/Enemies')
    const w = await mountOpen()

    // Act
    await choose(w, 'Scripts', 'New Folder')

    // Assert
    expect(asked.map((a) => a.title)).toEqual(['New folder in Scripts'])
    expect(params('asset.newFolder')).toEqual({ dir: '/w/Assets/Scripts', name: 'Enemies' })
    expect(w.find('form.ask').exists()).toBe(false)
  })

  it('makes a new file of any name and opens it', async () => {
    // Arrange
    f.api.ui.prompt = async () => 'Readme.md'
    f.answers['asset.newFile'] = done('/w/Assets/Scripts/Readme.md')
    const w = await mountOpen()

    // Act
    await choose(w, 'Scripts', 'New File')

    // Assert
    expect(params('asset.newFile')).toEqual({ dir: '/w/Assets/Scripts', name: 'Readme.md' })
    expect(f.opened).toEqual(['/w/Assets/Scripts/Readme.md'])
  })

  it('asks in its own bar in an editor without the box', async () => {
    // Arrange
    f.answers['asset.newFolder'] = done('/w/Assets/Scripts/Net')
    const w = await mountOpen()

    // Act
    await choose(w, 'Scripts', 'New Folder')
    const input = w.find('form.ask input')
    await input.setValue('a/b')
    const refused = (w.find('form.ask button.primary').element as HTMLButtonElement).disabled
    await input.setValue('Net')
    await w.find('form.ask').trigger('submit')
    await flushPromises()

    // Assert
    expect(refused).toBe(true)
    expect(params('asset.newFolder')).toEqual({ dir: '/w/Assets/Scripts', name: 'Net' })
    expect(w.find('form.ask').exists()).toBe(false)
  })

  it('renames the selected row on F2 and moves its tabs', async () => {
    // Arrange
    const asked: { value?: string }[] = []
    f.api.ui.prompt = async (spec) => (asked.push(spec), 'Hero.cs')
    const renamed: string[] = []
    f.api.session.renamed = (a, b) => void renamed.push(`${a} -> ${b}`)
    f.answers['asset.rename'] = done('/w/Assets/Scripts/Hero.cs')
    const w = await mountOpen()
    await row(w, 'Player.cs').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'F2' })
    await flushPromises()

    // Assert
    expect(asked.map((a) => a.value)).toEqual(['Player.cs'])
    expect(params('asset.rename')).toEqual({ path: '/w/Assets/Scripts/Player.cs', name: 'Hero.cs' })
    expect(renamed).toEqual(['/w/Assets/Scripts/Player.cs -> /w/Assets/Scripts/Hero.cs', '/w/Assets/Scripts/Player.cs.meta -> /w/Assets/Scripts/Hero.cs.meta'])
  })

  it('leaves a row that cannot be renamed or deleted alone on F2 and Delete', async () => {
    // Arrange
    let asked = 0
    f.api.ui.prompt = async () => (asked++, 'x')
    f.api.ui.ask = async () => (asked++, 'yes')
    const w = await mountOpen()
    await row(w, 'Assembly-CSharp').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'F2' })
    await w.find('.tree').trigger('keydown', { key: 'Delete' })
    await flushPromises()

    // Assert
    expect(asked).toBe(0)
    expect(w.find('form.ask').exists()).toBe(false)
  })

  it('deletes a folder after the editor’s question and closes the tabs in it', async () => {
    // Arrange
    const questions: { title: string; message: string[] }[] = []
    f.api.ui.ask = async (spec) => (questions.push(spec), 'yes')
    const closed: string[] = []
    f.api.session.close = async (id) => (closed.push(id), true)
    f.answers['asset.delete'] = () => null
    f.api.ide.tabs[1].dirty = true
    const w = await mountOpen()
    await row(w, 'AI').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'Delete' })
    await flushPromises()

    // Assert
    expect(questions).toEqual([{ title: 'Delete AI and everything in it, with its .meta?', message: ['Assets/Scripts/AI'], actions: expect.any(Array) }])
    expect(params('asset.delete')).toEqual({ path: '/w/Assets/Scripts/AI' })
    expect(closed).toEqual(['tab:/w/Assets/Scripts/AI/Enemy.cs', 'tab:/w/Assets/Scripts/AI/Enemy.cs.meta'])
    expect(f.api.ide.tabs[1].dirty).toBe(false)
  })

  it('deletes after its own bar in an editor without the question', async () => {
    // Arrange
    f.answers['asset.delete'] = () => null
    const w = await mountOpen()
    await row(w, 'Player.cs').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'Delete' })
    const text = w.find('form.ask .where').text()
    await w.find('form.ask').trigger('submit')
    await flushPromises()

    // Assert
    expect(text).toBe('Delete Player.cs, with its .meta?')
    expect(params('asset.delete')).toEqual({ path: '/w/Assets/Scripts/Player.cs' })
  })

  it('moves a file dropped on a folder and its tabs with it', async () => {
    // Arrange
    const renamed: string[] = []
    f.api.session.renamed = (a, b) => void renamed.push(`${a} -> ${b}`)
    f.answers['asset.move'] = done('/w/Assets/Scripts/AI/Player.cs')
    const w = await mountOpen()
    const data = { setData() {}, effectAllowed: '', dropEffect: '' }

    // Act
    await row(w, 'Player.cs').trigger('dragstart', { dataTransfer: data })
    await row(w, 'AI').trigger('dragover', { dataTransfer: data })
    const marked = row(w, 'AI').classes('drop')
    await row(w, 'AI').trigger('drop', { dataTransfer: data })
    await flushPromises()

    // Assert
    expect(marked).toBe(true)
    expect(params('asset.move')).toEqual({ path: '/w/Assets/Scripts/Player.cs', dir: '/w/Assets/Scripts/AI' })
    expect(renamed[0]).toBe('/w/Assets/Scripts/Player.cs -> /w/Assets/Scripts/AI/Player.cs')
  })

  it('refuses a drop where the file is already', async () => {
    // Arrange
    const w = await mountOpen()
    const data = { setData() {}, effectAllowed: '', dropEffect: '' }

    // Act
    await row(w, 'Player.cs').trigger('dragstart', { dataTransfer: data })
    await row(w, 'Scripts').trigger('dragover', { dataTransfer: data })
    const marked = row(w, 'Scripts').classes('drop')
    await row(w, 'Scripts').trigger('drop', { dataTransfer: data })
    await flushPromises()

    // Assert
    expect(marked).toBe(false)
    expect(f.calls.some((c) => c.method === 'asset.move')).toBe(false)
  })
})

describe('canDrop', () => {
  const folder = (dir: string): Node => ({ id: dir, label: dir.split('/').pop()!, icon: 'folder', kind: 'folder', dir })
  const file = (path: string): Node => ({ id: path, label: path.split('/').pop()!, icon: 'file', kind: 'file', path })

  it('takes a file or folder into another folder of the open one, not into itself or where it is', () => {
    // Arrange
    setApi(fake().api)
    store.workspace = { root: '/w', kind: 'unity', packages: [] }
    const scripts = folder('/w/Assets/Scripts')
    const ai = folder('/w/Assets/Scripts/AI')
    const art = folder('/w/Assets/Art')
    const away = folder('/elsewhere/Linked')
    const project: Node = { id: 'p', label: 'Game', icon: 'project', kind: 'project', dir: '/w', path: '/w/Game.csproj' }

    // Act + Assert
    expect(canDrop(scripts, art)).toBe(true)
    expect(canDrop(file('/w/Assets/Scripts/Player.cs'), ai)).toBe(true)
    expect(canDrop(file('/w/Assets/Scripts/Player.cs'), project)).toBe(true)
    expect(canDrop(scripts, scripts)).toBe(false)
    expect(canDrop(scripts, ai)).toBe(false)
    expect(canDrop(ai, scripts)).toBe(false)
    expect(canDrop(scripts, away)).toBe(false)
    expect(canDrop(project, art)).toBe(false)
  })
})

describe('validName', () => {
  it('refuses what a file cannot be named', () => {
    expect(['Player.cs', 'AI', 'a b.txt'].map(validName)).toEqual(['', '', ''])
    expect(['', ' ', 'a/b', 'a\\b', 'x.', '..', 'a:b'].every((n) => validName(n) !== '')).toBe(true)
  })
})

describe('Linked', () => {
  it('is no folder on disk, so nothing is done in it', () => {
    // Arrange: a file linked from outside the project's folder.
    const s = solution()
    s.items[0].project!.files.push({ rel: '../Shared/Util.cs', path: '/Shared/Util.cs', kind: 'compile' })

    // Act
    const find = (n: Node, ok: (n: Node) => boolean): Node | undefined => (ok(n) ? n : kids(n).map((c) => find(c, ok)).find(Boolean))
    const linked = find(solutionTree(s, '/', false), (n) => n.label.startsWith('Linked'))!

    // Assert
    expect(linked.dir).toBeUndefined()
    expect(canAdd(linked)).toBe(false)
    expect(canRename(linked)).toBe(false)
    expect(canDrop({ id: 'f', label: 'Player.cs', icon: '', kind: 'file', path: '/w/Assets/Scripts/Player.cs' }, linked)).toBe(false)
  })
})
