import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { setApi, store } from './api'
import SolutionExplorer from './SolutionExplorer.vue'
import { fake, solution, type Fake } from './test/fake'

let f: Fake

beforeEach(() => {
  f = fake()
  setApi(f.api)
  store.workspace = solution()
  store.clangd = '/usr/bin/clangd'
  store.job = ''
  store.ui.selected = null
})

function mountIt() {
  return mount(SolutionExplorer, { attachTo: document.body })
}

describe('SolutionExplorer', () => {
  it('draws the solution inside its own root, the startup project bold', async () => {
    // Arrange + Act
    const w = mountIt()
    await flushPromises()

    // Assert
    expect(w.element.classList.contains('bmx-c')).toBe(true)
    const rows = w.findAll('.row .label').map((r) => r.text())
    // The solution folders open with it, as Visual Studio opens them.
    expect(rows).toEqual(["Solution 'Game'", 'Libs', 'Core', 'Broken', 'Game'])
    expect(w.find('.row.startup').text()).toContain('Game')
    expect((w.find('select.config').element as HTMLSelectElement).value).toBe('Debug|x64')
    w.unmount()
  })

  it('switches the configuration through the backend', async () => {
    // Arrange
    f.answers.setConfiguration = () => ({ workspace: { ...solution(), active: { name: 'Release', platform: 'x64' } }, changed: true, clangd: 'x', debugger: 'gdb' })
    const w = mountIt()

    // Act
    await w.find('select.config').setValue('Release|x64')
    await flushPromises()

    // Assert
    expect(f.calls.find((c) => c.method === 'setConfiguration')?.params).toEqual({ configuration: 'Release', platform: 'x64' })
    expect(f.lspRequests.map((r) => r.method)).toEqual(['bmeditor/restart'])
    w.unmount()
  })

  it('opens its menu inside itself, under the editor’s menus, and closes it', async () => {
    // Arrange
    const w = mountIt()
    await flushPromises()
    const game = w.findAll('.row').find((r) => r.text().includes('Game') && !r.text().includes('Solution'))!

    // Act
    await game.trigger('contextmenu', { clientX: 40, clientY: 60 })
    const menu = w.find('.menu')
    const items = menu.findAll('button').map((b) => b.text())
    const inside = menu.exists() && w.element.contains(menu.element)
    const z = getComputedStyle(menu.element).zIndex
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()

    // Assert
    expect(inside).toBe(true)
    expect(Number(z) || 0).toBeLessThan(40)
    expect(items).toContain('Build')
    expect(items).toContain('Set as Startup Project')
    expect(w.find('.menu').exists()).toBe(false)
    w.unmount()
  })

  it('closes the menu when the window loses focus', async () => {
    // Arrange
    const w = mountIt()
    await flushPromises()
    await w.find('.row').trigger('contextmenu', { clientX: 10, clientY: 10 })

    // Act
    window.dispatchEvent(new Event('blur'))
    await flushPromises()

    // Assert
    expect(w.find('.menu').exists()).toBe(false)
    w.unmount()
  })

  it('offers Configure for a CMake project not configured yet', async () => {
    // Arrange
    store.workspace = { ...solution(), system: 'cmake', state: 'unconfigured' }
    f.answers.configure = () => null

    // Act
    const w = mountIt()
    await w.find('.notice button').trigger('click')
    await flushPromises()

    // Assert
    expect(w.find('.notice').text()).toContain('CMake has not configured')
    expect(f.calls.map((c) => c.method)).toContain('configure')
    w.unmount()
  })

  it('shows the selected project’s properties', async () => {
    // Arrange
    const w = mountIt()
    await flushPromises()
    const game = w.findAll('.row').find((r) => r.text().trim().startsWith('Game'))!

    // Act
    await game.trigger('click')

    // Assert
    const props = w.find('.bmx-c-properties')
    expect(props.text()).toContain('Application')
    expect(props.text()).toContain('c++20')
    expect(props.text()).toContain('_DEBUG')
    w.unmount()
  })
})
