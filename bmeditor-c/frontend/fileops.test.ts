import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { setApi, store } from './api'
import { canDrop, validName } from './fileops'
import SolutionExplorer from './SolutionExplorer.vue'
import { fake, solution, tab, type Fake } from './test/fake'
import type { Node } from './tree'

let f: Fake
const answer = () => ({ answer: { workspace: solution(), changed: false, clangd: 'x', debugger: 'gdb' } })

beforeEach(() => {
  f = fake('cpp', [tab('/w/Game/src/main.cpp', 'cpp')])
  setApi(f.api)
  store.workspace = solution()
  store.clangd = '/usr/bin/clangd'
  store.job = ''
  store.ui.selected = null
})

async function mountOpen() {
  const w = mount(SolutionExplorer, { attachTo: document.body })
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

describe('Solution Explorer file operations', () => {
  it('offers New, Rename and Delete as the Explorer does, filters in a Visual Studio project', async () => {
    // Arrange
    const w = await mountOpen()

    // Act
    const filter = (await menuOf(w, 'Source Files')).map((b) => b.text())
    const file = (await menuOf(w, 'main.cpp')).map((b) => b.text())
    const project = (await menuOf(w, 'Game')).map((b) => b.text())
    const folder = (await menuOf(w, 'src')).map((b) => b.text())

    // Assert
    expect(filter).toEqual(expect.arrayContaining(['New File…', 'New Filter…', 'Rename…F2', 'DeleteDel']))
    expect(file).toEqual(expect.arrayContaining(['Rename…F2', 'Exclude From Project', 'DeleteDel']))
    expect(project).toEqual(expect.arrayContaining(['New File…', 'New Filter…']))
    expect(project.some((x) => x.startsWith('Rename') || x.startsWith('Delete'))).toBe(false)
    expect(folder).toEqual(expect.arrayContaining(['New Folder…']))
    w.unmount()
  })

  it('asks for a new file’s name in the editor’s box and opens the file', async () => {
    // Arrange
    const asked: unknown[] = []
    f.api.ui.prompt = async (spec) => (asked.push(spec), 'enemy.cpp')
    const opened: string[] = []
    f.api.session.openFile = async (path: string) => void opened.push(path)
    f.answers.newFile = () => ({ ...answer(), path: '/w/Game/src/enemy.cpp' })
    const w = await mountOpen()

    // Act
    await choose(w, 'Source Files', 'New File')

    // Assert
    expect(asked).toEqual([expect.objectContaining({ title: 'New file in Source Files' })])
    expect(f.calls.find((c) => c.method === 'newFile')?.params).toEqual({
      parent: { kind: 'filter', dir: '/w/Game/src', filter: 'Source Files', project: '/w/Game/Game.vcxproj' },
      name: 'enemy.cpp',
    })
    expect(opened).toEqual(['/w/Game/src/enemy.cpp'])
    w.unmount()
  })

  it('asks in a bar of its own in an editor without the box', async () => {
    // Arrange
    f.answers.newFolder = answer
    const w = await mountOpen()

    // Act
    await choose(w, 'src', 'New Folder')
    const input = w.find('form.ask input')
    await input.setValue('a/b')
    const refused = (w.find('form.ask button.primary').element as HTMLButtonElement).disabled
    await input.setValue('net')
    await w.find('form.ask').trigger('submit')
    await flushPromises()

    // Assert
    expect(refused).toBe(true)
    expect(f.calls.find((c) => c.method === 'newFolder')?.params).toEqual({ parent: { kind: 'filter', dir: '/w/Core/src', project: '/w/Core/Core.vcxproj' }, name: 'net' })
    expect(w.find('form.ask').exists()).toBe(false)
    w.unmount()
  })

  it('renames the selected row on F2 and moves the tabs on it', async () => {
    // Arrange
    f.api.ui.prompt = async () => 'game.cpp'
    const renamed: string[] = []
    f.api.session.renamed = (a, b) => void renamed.push(`${a} -> ${b}`)
    f.answers.renameNode = () => ({ ...answer(), moved: [{ from: '/w/Game/src/main.cpp', to: '/w/Game/src/game.cpp' }] })
    const w = await mountOpen()
    await row(w, 'main.cpp').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'F2' })
    await flushPromises()

    // Assert
    expect(f.calls.find((c) => c.method === 'renameNode')?.params).toEqual({ node: { kind: 'file', path: '/w/Game/src/main.cpp', project: '/w/Game/Game.vcxproj' }, name: 'game.cpp' })
    expect(renamed).toEqual(['/w/Game/src/main.cpp -> /w/Game/src/game.cpp'])
    w.unmount()
  })

  it('deletes after the editor’s question and closes the file’s tab', async () => {
    // Arrange
    const questions: { title: string }[] = []
    f.api.ui.ask = async (spec) => (questions.push(spec), 'yes')
    const closed: string[] = []
    f.api.session.close = async (id) => (closed.push(id), true)
    f.answers.deleteNodes = answer
    const w = await mountOpen()
    await row(w, 'main.cpp').trigger('click')

    // Act
    await w.find('.tree').trigger('keydown', { key: 'Delete' })
    await flushPromises()

    // Assert
    expect(questions.map((q) => q.title)).toEqual(['Delete main.cpp?'])
    expect(f.calls.find((c) => c.method === 'deleteNodes')?.params).toEqual({ nodes: [{ kind: 'file', path: '/w/Game/src/main.cpp', project: '/w/Game/Game.vcxproj' }], exclude: false })
    expect(closed).toEqual(['tab:/w/Game/src/main.cpp'])
    w.unmount()
  })

  it('says a filter leaves the project with its files kept', async () => {
    // Arrange
    const questions: string[] = []
    f.api.ui.ask = async (spec) => (questions.push(spec.title), null)
    const w = await mountOpen()

    // Act
    await choose(w, 'Header Files', 'Delete')

    // Assert
    expect(questions).toEqual(['Take the filter Header Files and its files out of the project? The files stay on disk.'])
    expect(f.calls.some((c) => c.method === 'deleteNodes')).toBe(false)
    w.unmount()
  })

  it('moves a file dropped on a filter', async () => {
    // Arrange
    f.answers.moveNodes = answer
    const w = await mountOpen()
    const data = { setData() {}, effectAllowed: '', dropEffect: '' }

    // Act
    await row(w, 'main.cpp').trigger('dragstart', { dataTransfer: data })
    await row(w, 'Header Files').trigger('dragover', { dataTransfer: data })
    const marked = row(w, 'Header Files').classes('drop')
    await row(w, 'Header Files').trigger('drop', { dataTransfer: data })
    await flushPromises()

    // Assert
    expect(marked).toBe(true)
    expect(f.calls.find((c) => c.method === 'moveNodes')?.params).toEqual({
      nodes: [{ kind: 'file', path: '/w/Game/src/main.cpp', project: '/w/Game/Game.vcxproj' }],
      target: { kind: 'filter', dir: '/w/Game/src', filter: 'Header Files', project: '/w/Game/Game.vcxproj' },
    })
    w.unmount()
  })
})

describe('canDrop', () => {
  const at = (id: string, place: Node['place']): Node => ({ id, label: id, icon: '', kind: place?.kind === 'file' ? 'file' : 'filter', place })
  const game = '/w/Game/Game.vcxproj'

  it('takes a folder into another, not into itself or another Visual Studio project', () => {
    // Arrange
    const src = at('p/filter:src', { kind: 'filter', filter: 'src', project: game })
    const inner = at('p/filter:src/filter:x', { kind: 'filter', filter: 'src\\x', project: game })
    const other = at('q/filter:y', { kind: 'filter', filter: 'y', project: '/w/Core/Core.vcxproj' })
    const lib = at('p/filter:lib', { kind: 'filter', filter: 'lib', project: game })

    // Act + Assert
    expect(canDrop(src, lib)).toBe(true)
    expect(canDrop(src, inner)).toBe(false)
    expect(canDrop(src, src)).toBe(false)
    expect(canDrop(src, other)).toBe(false)
  })
})

describe('validName', () => {
  it('refuses what a file cannot be named', () => {
    expect(['main.cpp', 'Private', 'a b.h'].map(validName)).toEqual(['', '', ''])
    expect(['', ' ', 'a/b', 'a\\b', 'x.', '..', 'a:b'].every((n) => validName(n) !== '')).toBe(true)
  })
})
