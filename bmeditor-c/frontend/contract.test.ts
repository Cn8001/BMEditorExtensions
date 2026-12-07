import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { store } from './api'
import activate, { keydown, ours } from './index'
import { fake, solution, tab, type Fake } from './test/fake'

// What the extension adds to the editor must not take what is the
// editor's: its keys, its toolbar in other projects, its Explorer.

function key(init: KeyboardEventInit): KeyboardEvent {
  return new KeyboardEvent('keydown', init)
}

let f: Fake

function start(kind = 'cpp', tabs = [tab('/w/src/main.cpp', 'cpp')], clangd = '/usr/bin/clangd') {
  f = fake(kind, tabs)
  f.answers.workspace = () => ({ workspace: solution(), changed: false, clangd, debugger: 'gdb' })
  activate(f.api)
}

beforeEach(() => {
  store.workspace = null
})

describe('register', () => {
  it('is called once, with every id the extension’s own', async () => {
    // Arrange + Act
    start()
    await flushPromises()

    // Assert
    expect(f.registered).toHaveLength(1)
    const c = f.registered[0]
    for (const cmd of c.commands ?? []) expect(cmd.id).toMatch(/^c-/)
    for (const s of c.sidebar ?? []) expect(s.id).toMatch(/^c-/)
    expect(c.languages?.map((l) => l.id)).toEqual(['c', 'cpp', 'c-header', 'cpp-header'])
    expect(f.lspListeners).toEqual(['c textDocument/inactiveRegions', 'cpp textDocument/inactiveRegions', 'c-header textDocument/inactiveRegions', 'cpp-header textDocument/inactiveRegions', 'cpp bmeditor/clangdInstalled'])
  })

  it('shows the Solution Explorer beside the files only with a workspace', async () => {
    // Arrange
    start()
    const sidebar = f.registered[0].sidebar![0]

    // Act
    const before = sidebar.when!()
    await flushPromises()
    const after = sidebar.when!()

    // Assert
    expect(sidebar.replaces).toBe('explorer')
    expect(before).toBe(false)
    expect(after).toBe(true)
  })
})

describe('the Solution Explorer', () => {
  it('opens by itself when a C or C++ project loads', async () => {
    for (const kind of ['c', 'cpp']) {
      // Arrange
      start(kind)
      f.api.ide.sidebarView = 'git'

      // Act
      await flushPromises()

      // Assert
      expect(f.api.ide.sidebarOpen).toBe(true)
      expect(f.api.ide.sidebarView).toBe('explorer')
      expect(f.api.ide.explorerAlt).toBe('c-solution')
      store.workspace = null
    }
  })

  it('leaves another language’s project to its own Explorer, C#’s too', async () => {
    for (const kind of ['csharp', 'unity', 'go']) {
      // Arrange
      start(kind)

      // Act
      await flushPromises()

      // Assert
      expect(f.api.ide.explorerAlt).toBe('')
      expect(f.api.ide.sidebarOpen).toBe(false)
    }
  })

  it('opens once a folder: going back to the files stays', async () => {
    // Arrange
    start('cpp')
    await flushPromises()
    f.api.ide.explorerAlt = ''

    // Act: the workspace loads again (settings closed, a regenerate).
    store.workspace = { ...solution() }
    await flushPromises()

    // Assert
    expect(f.api.ide.explorerAlt).toBe('')
  })

  it('loads the workspace again once clangd is installed', async () => {
    // Arrange
    start('cpp', [], '')
    await flushPromises()
    expect(store.clangd).toBe('')
    f.answers.workspace = () => ({ workspace: solution(), changed: false, clangd: '/data/clangd/clangd_23.1.0/bin/clangd', debugger: 'gdb' })

    // Act
    for (const fn of f.lspHandlers['cpp bmeditor/clangdInstalled']) fn({ version: '23.1.0' })
    await flushPromises()

    // Assert
    expect(store.clangd).toBe('/data/clangd/clangd_23.1.0/bin/clangd')
  })
})

describe('the project toolbar', () => {
  it('serves C and C++ projects', async () => {
    for (const kind of ['c', 'cpp']) {
      // Arrange
      start(kind)
      await flushPromises()

      // Act + Assert
      expect(f.registered[0].project!.when!()).toBe(true)
    }
  })

  it('leaves other languages’ projects alone, even with C files in them', async () => {
    for (const kind of ['go', 'csharp', 'vlang', 'python']) {
      // Arrange
      start(kind)
      await flushPromises()

      // Act + Assert
      expect(store.workspace).not.toBeNull()
      expect(ours()).toBe(false)
    }
  })

  it('takes a folder of no kind only for a build system, not loose sources', async () => {
    // Arrange
    start('empty')
    await flushPromises()

    // Act
    const solutionFolder = ours()
    store.workspace = { ...solution(), system: 'loose' }
    const looseFolder = ours()

    // Assert
    expect(solutionFolder).toBe(true)
    expect(looseFolder).toBe(false)
  })
})

describe('keydown', () => {
  it('leaves the editor’s keys to the editor', () => {
    // Arrange
    start()
    const keys: KeyboardEventInit[] = [
      { key: 's', code: 'KeyS', ctrlKey: true },
      { key: 'p', code: 'KeyP', ctrlKey: true },
      { key: 'F5', code: 'F5' },
      { key: 'B', code: 'KeyB', ctrlKey: true, shiftKey: true },
      { key: 'o', code: 'KeyO', ctrlKey: true },
      { key: 'o', code: 'KeyO', altKey: true, ctrlKey: true },
      { key: 'F', code: 'KeyF', altKey: true, shiftKey: true }, // the editor formats through clangd
      { key: 'a', code: 'KeyA' },
    ]

    // Act + Assert
    for (const k of keys) expect(keydown(key(k)), JSON.stringify(k)).toBe(false)
  })

  it('takes Alt+O only in a C or C++ tab', () => {
    // Arrange
    start('cpp', [tab('/w/main.go', 'go')])

    // Act
    const inGo = keydown(key({ key: 'o', code: 'KeyO', altKey: true }))
    f.api.ide.tabs.push(tab('/w/src/main.cpp', 'cpp'))
    f.api.ide.activeId = 'tab:/w/src/main.cpp'
    const inCpp = keydown(key({ key: 'o', code: 'KeyO', altKey: true }))

    // Assert
    expect(inGo).toBe(false)
    expect(inCpp).toBe(true)
    expect(f.lspRequests[0]).toEqual({ language: 'cpp', method: 'textDocument/switchSourceHeader', params: { uri: 'file:///w/src/main.cpp' } })
  })

  it('takes Alt+O in a header too, .h and .hpp alike', () => {
    // Arrange
    start('cpp', [tab('/w/src/a.h', 'c-header'), tab('/w/src/b.hpp', 'cpp-header')])

    // Act
    f.api.ide.activeId = 'tab:/w/src/a.h'
    const inH = keydown(key({ key: 'o', code: 'KeyO', altKey: true }))
    f.api.ide.activeId = 'tab:/w/src/b.hpp'
    const inHpp = keydown(key({ key: 'o', code: 'KeyO', altKey: true }))

    // Assert
    expect([inH, inHpp]).toEqual([true, true])
    expect(f.lspRequests.map((r) => r.language)).toEqual(['c-header', 'cpp-header'])
  })
})
