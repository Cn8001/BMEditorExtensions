import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contributions, ExtensionAPI } from '../bmext/bmeditor'
import { attachAny, page, setUp, store, type Process, type Project } from './api'
import activate from './index'
import { languages } from './languages'
import { lines, parse } from './log'
import UnrealMenu from './UnrealMenu.vue'
import UnrealPanel from './UnrealPanel.vue'

const project = (over: Partial<Project> = {}): Project => ({
  name: 'Arena', plugin: '', file: '/g/Arena.uproject', dir: '/g', association: '5.8', engine: '/ue', version: '5.8.4', installed: true,
  targets: [{ name: 'Arena', type: 'Game' }, { name: 'ArenaEditor', type: 'Editor' }],
  modules: [{ name: 'Arena', dir: '/g/Source/Arena' }, { name: 'Net', dir: '/g/Plugins/Net/Source/Net' }],
  platform: 'Linux', generated: true, untouched: false, ...over,
})
const editor = (pid: number, ours = true): Process => ({ pid, name: 'UnrealEditor', path: '/ue/UnrealEditor', args: '', ours })

let answers: Record<string, (p: any) => unknown>
let calls: { method: string; params: any }[]
let toasts: string[]
let shown: string[]
let heard: Record<string, (p: any) => void>
let registered: Contributions
let ide: any
let api: any
let w: VueWrapper | undefined

async function open(p: Project | null, settings: Record<string, string> = {}) {
  answers.project = () => p
  api.settings = async () => ({ values: settings, secrets: {} })
  activate(api as ExtensionAPI)
  await flushPromises()
}
const methods = () => calls.map((c) => c.method)
const command = (id: string) => registered.commands!.find((c) => c.id === id)!

beforeEach(() => {
  localStorage.clear()
  Object.assign(store, { project: null, job: '', stopping: false, tab: 'package', processes: null, packaged: false })
  calls = []
  toasts = []
  shown = []
  heard = {}
  answers = { setup: () => ['c.program=x'], generate: () => null, package: () => null, 'class.kinds': () => [{ id: 'actor', label: 'Actor', base: 'AActor' }], 'log.follow': () => '/g/Saved/Logs/Arena.log' }
  ide = reactive({ folder: '/g', activeId: '', tabs: [], settingsOpen: false })
  api = {
    base: '/ext/', ide, register: (c: Contributions) => (registered = c), components: {},
    call: async (method: string, params: any) => {
      calls.push({ method, params })
      if (!answers[method]) throw { message: 'no ' + method }
      return answers[method](params)
    },
    on: (m: string, cb: any) => (heard[m] = cb),
    session: { openFile: vi.fn(async () => {}) },
    ui: {
      toast: (_k: string, t: string, d = '') => void toasts.push(`${t} ${d}`), toastFailure: (t: string, f: any) => void toasts.push(`${t} ${f.message}`),
      failureOf: (e: any) => ({ code: '', message: e.message }), setProblems: vi.fn(), showPanel: (id: string) => void shown.push(id),
      output: () => {}, showOutput: () => {}, openSettings: () => {}, activeTab: () => ide.tabs[0],
    },
    debug: { start: vi.fn(async () => true), status: () => 'idle' },
  }
  page.reload = vi.fn()
})
afterEach(() => {
  w?.unmount()
  w = undefined
})

describe('the extension', () => {
  it('leaves the C/C++ extension its toolbar and files', async () => {
    await open(project())

    expect(registered.project).toBeUndefined()
    expect(registered.languages!.map((l) => l.id)).toEqual(['uproject', 'uplugin'])
  })

  it('shows nothing in a folder that is not Unreal’s', async () => {
    await open(null)
    w = mount(UnrealMenu)

    expect(w.text()).toBe('')
    expect(registered.commands!.some((c) => c.when!())).toBe(false)
  })
})

describe('setting up C/C++', () => {
  it('happens by itself in a new project, and loads the settings', async () => {
    await open(project({ untouched: true }))

    expect(methods()).toContain('setup')
    expect(page.reload).toHaveBeenCalledOnce()
  })

  it('leaves a project that has settings, and one when it is turned off', async () => {
    await open(project())
    await open(project({ untouched: true }), { autoSetup: 'false' })

    expect(methods()).not.toContain('setup')
  })

  it('does not load over unsaved changes', async () => {
    ide.tabs = [{ dirty: true }]
    await open(project({ untouched: true }))

    expect(page.reload).not.toHaveBeenCalled()
    expect(toasts.join()).toContain('Reload the window')
  })

  it('generates the project files first when asked, and only then', async () => {
    await open(project({ untouched: true, generated: false }))
    expect(methods()).not.toContain('generate')

    await setUp()
    expect(methods()).not.toContain('setup')
    answers.project = () => project({ untouched: true })
    heard['unreal/exit']({ what: 'generate', error: '' })
    await flushPromises()

    expect(methods().filter((m) => m === 'generate' || m === 'setup')).toEqual(['generate', 'setup'])
  })

  it('leaves the settings alone when only the project files are asked for', async () => {
    await open(project())
    await command('unreal-generate').run()
    heard['unreal/exit']({ what: 'generate', error: '' })
    await flushPromises()

    expect(methods()).not.toContain('setup')
  })
})

describe('a plugin on its own', () => {
  const plugin = { plugin: '/g/Arena.uplugin', untouched: true, generated: false }

  it('gets its files generated and its settings, by itself', async () => {
    await open(project(plugin))
    expect(methods()).toContain('generate')
    answers.project = () => project({ ...plugin, generated: true })
    heard['unreal/exit']({ what: 'generate', error: '' })
    await flushPromises()

    expect(methods()).toContain('setup')
  })

  it('has nothing to package or play', async () => {
    await open(project({ ...plugin, untouched: false }))
    w = mount(UnrealPanel)

    expect(w.find('nav').text()).not.toContain('Package')
    expect(command('unreal-package').when!()).toBe(false)
  })
})

describe('the files', () => {
  it('are coloured as JSON', () => {
    const tree = languages[1].support().language.parser.parse('{ "Installed": false, "Version": 1 }')
    const names = new Set<string>()
    tree.iterate({ enter: (n: { name: string }) => void names.add(n.name) })

    expect([...names].join(' ')).toMatch(/property/)
    expect([...names].join(' ')).toMatch(/number/)
  })
})

describe('attaching', () => {
  it('takes the one program with the project open', async () => {
    await open(project())
    const launch = { adapter: 'c/gdb', request: 'attach', args: { pid: 7 } }
    answers.processes = () => [editor(7), editor(8, false)]
    answers.attach = () => ({ launch, help: '' })

    await attachAny()

    expect(api.debug.start).toHaveBeenCalledWith(launch)
    expect(shown).toEqual([])
  })

  it('asks which of several, and says what stops it', async () => {
    await open(project())
    answers.processes = () => [editor(7), editor(8)]
    answers.attach = (p) => ({ launch: p, help: 'ptrace_scope' })
    api.debug.start = vi.fn(async () => false)

    await attachAny()
    w = mount(UnrealPanel)
    await flushPromises()
    expect(api.debug.start).not.toHaveBeenCalled()
    await w.findAll('.process button')[1].trigger('click')
    await flushPromises()

    expect(shown).toEqual(['unreal'])
    expect(api.debug.start.mock.calls[0][0].pid).toBe(8)
    expect(toasts.join()).toContain('ptrace_scope')
  })
})

describe('the panel', () => {
  it('packages with the choices, and keeps them', async () => {
    await open(project())
    w = mount(UnrealPanel)

    await w.findAll('select')[1].setValue('Shipping')
    await w.find('form').trigger('submit')
    await flushPromises()

    expect(calls.find((c) => c.method === 'package')!.params).toMatchObject({ platform: 'Linux', configuration: 'Shipping', pak: true })
    expect(w.text()).toContain('Stop')
    heard['unreal/exit']({ what: 'package', error: '' })
    store.pack.configuration = ''
    await open(project())
    expect(store.pack.configuration).toBe('Shipping')
  })

  it('makes a class beside the open file', async () => {
    ide.tabs = [{ path: '/g/Plugins/Net/Source/Net/Public/Peers/Peer.h' }]
    answers['class.new'] = () => ({ header: '/h', source: '/c' })
    await open(project())
    store.tab = 'class'
    w = mount(UnrealPanel)
    await flushPromises()

    await w.find('input').setValue('Host')
    expect(w.text()).toContain('AHost')
    await w.find('form').trigger('submit')
    await flushPromises()

    expect(calls.find((c) => c.method === 'class.new')!.params).toEqual({ kind: 'actor', name: 'Host', module: 'Net', folder: 'Peers' })
    expect(api.session.openFile.mock.calls).toEqual([['/c'], ['/h']])
  })

  it('filters the log, which starts over with Unreal', async () => {
    await open(project())
    store.tab = 'log'
    w = mount(UnrealPanel)
    heard['unreal/log']({ fresh: true, lines: ['LogOld: x'] })
    heard['unreal/log']({ fresh: true, lines: ['LogInit: ok', '[2026.12.22-07.48.55:123][  0]LogTemp: Warning: low'] })
    await flushPromises()
    await w.find('select').setValue('warning')

    expect(lines.value).toHaveLength(2)
    expect(w.findAll('.lines > div').map((x) => x.text())).toEqual(['[2026.12.22-07.48.55:123][  0]LogTemp: Warning: low'])
    expect(parse('LogX: Error: no')).toMatchObject({ level: 'error', category: 'LogX' })
  })
})
