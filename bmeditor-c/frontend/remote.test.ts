import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { setConfiguration, store } from './api'
import activate from './index'
import { start } from './jobs'
import { popup } from './remote'
import SolutionExplorer from './SolutionExplorer.vue'
import { fake, solution, type Fake } from './test/fake'

// The Solution Explorer in a window of its own: the main window opens it
// and does what it asks; the window only shows.

const answer = () => ({ workspace: solution(), changed: false, clangd: '/usr/bin/clangd', debugger: 'gdb' })

let f: Fake
let shown: Set<string>

function editor(own: boolean, inPopup = false) {
  f = fake('cpp')
  shown = new Set()
  Object.assign(f.api.ui, {
    inPopup,
    openPopup: async (id: string) => void shown.add(id),
    closePopup: async (id: string) => void shown.delete(id),
    popupOpen: (id: string) => shown.has(id),
  })
  f.api.settings = async () => ({ values: { solutionExplorerPopup: String(own) }, secrets: {} })
  f.answers.workspace = answer
  f.answers.setConfiguration = answer
  f.answers['ui.tell'] = f.answers['ui.do'] = () => null
  activate(f.api)
}

const beside = () => f.registered[0].sidebar![0].when!()
const methods = () => f.calls.map((c) => c.method)

beforeEach(() => {
  Object.assign(store, { workspace: null, popup: false, job: '', debugging: false, loading: false })
})

describe('the setting', () => {
  it('opens the Solution Explorer beside the files when it is off', async () => {
    editor(false)
    await flushPromises()

    expect(shown.size).toBe(0)
    expect(beside()).toBe(true)
    expect(f.api.ide.explorerAlt).toBe('c-solution')
    expect(methods()).not.toContain('ui.tell')
  })

  it('opens it as a popup when it is on, and not beside the files', async () => {
    editor(true)
    await flushPromises()

    expect([...shown]).toEqual([popup])
    expect(beside()).toBe(false)
    expect(f.api.ide.explorerAlt).toBe('')
    expect(methods()).toContain('ui.tell')
  })

  it('moves it as the setting changes', async () => {
    // Arrange
    editor(false)
    await flushPromises()
    const set = async (own: boolean) => {
      f.api.ide.settingsOpen = true
      await flushPromises()
      f.api.settings = async () => ({ values: { solutionExplorerPopup: String(own) }, secrets: {} })
      f.api.ide.settingsOpen = false
      await flushPromises()
    }

    // Act + Assert
    await set(true)
    expect(shown.has(popup)).toBe(true)
    expect(beside()).toBe(false)
    await set(false)
    expect(shown.has(popup)).toBe(false)
    expect(beside()).toBe(true)
  })

  it('stays beside the files in an editor without popups', async () => {
    f = fake('cpp')
    f.answers.workspace = answer
    f.api.settings = async () => ({ values: { solutionExplorerPopup: 'true' }, secrets: {} })
    activate(f.api)
    await flushPromises()

    expect(beside()).toBe(true)
  })
})

describe('the main window', () => {
  it('does what the popup asks', async () => {
    editor(true)
    await flushPromises()

    f.notify('c/do', { action: 'setConfiguration', args: [{ name: 'Release', platform: 'x64' }] })
    f.notify('c/do', { action: 'nothing' })
    await flushPromises()

    expect(f.calls.find((c) => c.method === 'setConfiguration')?.params).toEqual({ configuration: 'Release', platform: 'x64' })
  })
})

describe('the popup', () => {
  it('shows the main window’s workspace, and leaves the work to it', async () => {
    // Arrange
    f = fake('cpp')
    let job = 'build'
    f.answers.view = () => ({ ...answer(), job })
    f.answers['ui.do'] = () => null
    ;(f.api.ui as { inPopup?: boolean }).inPopup = true
    activate(f.api)
    await flushPromises()

    // Act
    const jobAtFirst = store.job
    job = ''
    f.notify('c/exit', {})
    await start('build', 'Game')
    await setConfiguration({ name: 'Release' })
    f.notify('c/view', { debugging: true, loading: false })
    await flushPromises()

    // Assert
    expect(store.workspace?.name).toBe('Game')
    expect([jobAtFirst, store.job, store.debugging]).toEqual(['build', '', true])
    expect(f.registered).toHaveLength(1)
    expect(Object.keys(f.registered[0])).toEqual(['popups'])
    expect(f.calls.filter((c) => c.method === 'ui.do').map((c) => c.params)).toEqual([
      { action: 'tell', args: [] },
      { action: 'start', args: ['build', 'Game'] },
      { action: 'setConfiguration', args: [{ name: 'Release' }] },
    ])
    expect(methods()).not.toContain('build')
    expect(methods().filter((m) => m === 'view')).toHaveLength(2)
  })

  it('asks for a name over the tree: its window does not draw the editor’s box', async () => {
    // Arrange
    f = fake('cpp')
    f.answers.view = () => ({ ...answer(), job: '' })
    f.answers['ui.do'] = () => null
    let asked = false
    Object.assign(f.api.ui, { inPopup: true, prompt: async () => ((asked = true), null) })
    activate(f.api)
    await flushPromises()
    const w = mount(SolutionExplorer)
    await flushPromises()
    const vm = w.vm as any
    const row = vm.rows.find((r: any) => r.node.place?.kind === 'project' && r.node.label === 'Game')

    // Act
    vm.entries(row.node).find((e: any) => e.label === 'New File…').run()
    await flushPromises()

    // Assert
    expect(asked).toBe(false)
    expect(w.find('form.ask').exists()).toBe(true)
    w.unmount()
  })
})
