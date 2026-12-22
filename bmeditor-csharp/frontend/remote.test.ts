import { EditorState } from '@codemirror/state'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fake, solution, tab, type Fake } from './test/fake'

// The Solution Explorer in a window of its own. Each window loads the
// extension by itself, as the editor does, and the backend between them is
// ui.do and ui.tell, which reach every window.

interface Window {
  f: Fake
  store: typeof import('./api').store
  registered: any
  Explorer: any
}

const manifest = '/w/Packages/net/package.json'
const workspace = { root: '/w', kind: 'unity', unityVersion: '6000.0.1f1', packages: [] }
let windows: { hear: Record<string, ((p: any) => void)[]> }[]
let shown: Set<string>
let own: string
let texts: Record<string, EditorState>
let views: VueWrapper[]

async function open(inPopup: boolean, popups = true): Promise<Window> {
  vi.resetModules()
  const f = fake([tab('/w/Assets/Scripts/AI/Enemy.cs'), tab(manifest, 'json')])
  const hear: Record<string, ((p: any) => void)[]> = {}
  windows.push({ hear })
  const reach = (method: string) => (p: unknown) => {
    const said = JSON.stringify(p)
    for (const w of windows) for (const cb of w.hear[method] ?? []) cb(JSON.parse(said))
    return null
  }
  Object.assign(f.answers, {
    workspace: () => ({ workspace, solutions: ['/w/Game.sln', '/w/Other.sln'] }),
    solution: () => solution(),
    'unity.watch': () => ({ path: '', exists: false, matches: true, project: '', messages: [] }),
    'ui.do': reach('csharp/do'),
    'ui.tell': reach('csharp/view'),
    'asset.rename': () => ({ path: '/w/Assets/Scripts/AI/Foe.cs' }),
    'asset.delete': () => null,
  })
  const w = { f } as Window
  Object.assign(f.api, {
    components: { DropMenu: {} },
    register: (c: unknown) => (w.registered = c),
    on: (m: string, cb: (p: any) => void) => ((hear[m] ??= []).push(cb), () => {}),
    settings: async () => ({ values: { solutionExplorerPopup: own }, secrets: {} }),
  })
  Object.assign(f.api.ui, { inPopup, showOutput: () => {} })
  if (popups) {
    Object.assign(f.api.ui, {
      openPopup: async (id: string) => void shown.add(id),
      closePopup: async (id: string) => void shown.delete(id),
      popupOpen: (id: string) => shown.has(id),
    })
  }
  // Only the main window has the tabs' text.
  Object.assign(f.api.session, {
    textOf: (id: string) => (inPopup ? '' : (texts[id]?.doc.toString() ?? '')),
    stateOf: (id: string) => (inPopup ? undefined : texts[id]),
    dispatchTo: (id: string, spec: any) => {
      texts[id] = texts[id].update(spec).state
      const t = f.api.ide.tabs.find((x) => x.id === id)!
      t.version++
    },
    renamed: vi.fn(),
    close: vi.fn(async () => {}),
  })
  const index = await import('./index')
  w.store = (await import('./api')).store
  w.Explorer = (await import('./SolutionExplorer.vue')).default
  index.default(f.api)
  await flushPromises()
  return w
}

async function show(w: Window) {
  const v = mount(w.Explorer, { attachTo: document.body })
  views.push(v)
  await flushPromises()
  const vm = v.findComponent({ name: 'SolutionPanel' }).vm as any
  for (let i = 0; i < 6; i++) {
    for (const r of vm.rows) vm.open.add(r.node.id)
    await flushPromises()
  }
  return v
}

const labels = (v: VueWrapper) => v.findAll('.row .label').map((x) => x.text())
const beside = (w: Window) => w.registered.sidebar[0].when()
const command = (w: Window, id: string) => w.registered.commands.find((c: any) => c.id === id).run()

async function choose(v: VueWrapper, label: string, entry: string) {
  await v.findAll('.row').find((x) => x.find('.label').text() === label)!.trigger('contextmenu', { clientX: 1, clientY: 1 })
  await v.findAll('.menu button').find((b) => b.text().startsWith(entry))!.trigger('click')
  await flushPromises()
}

beforeEach(() => {
  windows = []
  views = []
  shown = new Set()
  own = 'true'
  texts = { ['tab:' + manifest]: EditorState.create({ doc: '{\n  "name": "com.acme.net",\n  "version": "1.0.0"\n}\n' }) }
})
afterEach(() => views.forEach((v) => v.unmount()))

describe('the setting', () => {
  it('keeps the Solution Explorer beside the files when off', async () => {
    own = 'false'
    const main = await open(false)

    expect(shown.size).toBe(0)
    expect(beside(main)).toBe(true)
    expect(main.f.calls.map((c) => c.method)).not.toContain('ui.tell')
  })

  it('opens a window with the project when on, and leaves Assemblies beside the files', async () => {
    const main = await open(false)

    expect([...shown]).toEqual(['solution'])
    expect(beside(main)).toBe(false)
    expect(main.registered.sidebar[1].when()).toBe(true)
  })

  it('moves it when Settings closes', async () => {
    own = 'false'
    const main = await open(false)
    const set = async (v: string) => {
      main.f.api.ide.settingsOpen = true
      await flushPromises()
      own = v
      main.f.api.ide.settingsOpen = false
      await flushPromises()
    }

    await set('true')
    expect([shown.size, beside(main)]).toEqual([1, false])
    await set('false')
    expect([shown.size, beside(main), main.f.api.ide.explorerAlt]).toEqual([0, true, 'csharp-solution-explorer'])
  })

  it('does nothing in an editor without popups', async () => {
    const main = await open(false, false)

    expect(beside(main)).toBe(true)
  })
})

describe('the two windows', () => {
  it('show the same solution, and pick it in either', async () => {
    const main = await open(false)
    const pop = await open(true)
    const v = await show(pop)
    expect(Object.keys(pop.registered)).toEqual(['popups'])
    expect(labels(v)).toContain('Enemy.cs')

    await v.find('select[title=Solution]').setValue('/w/Other.sln')
    await flushPromises()
    expect(main.store.solutionPath).toBe('/w/Other.sln')

    main.store.solutionPath = '/w/Game.sln'
    await flushPromises()
    expect(pop.store.solutionPath).toBe('/w/Game.sln')
    expect(pop.f.calls.filter((c) => c.method === 'solution').map((c: any) => c.params.path)).toEqual(['/w/Game.sln', '/w/Other.sln', '/w/Game.sln'])
  })

  it('reads a folder without a solution file, once', async () => {
    const main = await open(false)
    main.store.solutions = []
    main.store.solutionPath = ''
    const pop = await open(true)
    const v = await show(pop)

    expect(labels(v)).toContain('Enemy.cs')
    expect(pop.f.calls.filter((c) => c.method === 'solution')).toHaveLength(1)
  })

  it('rename and delete in the popup, and the main window’s tabs follow', async () => {
    const main = await open(false)
    const pop = await open(true)
    const boxed = vi.fn(async () => null)
    Object.assign(pop.f.api.ui, { prompt: boxed, ask: boxed })
    const v = await show(pop)

    await choose(v, 'Enemy.cs', 'Rename')
    await v.find('form.ask input').setValue('Foe.cs')
    await v.find('form.ask').trigger('submit')
    await flushPromises()
    await choose(v, 'Enemy.cs', 'Delete')
    await v.find('form.ask').trigger('submit')
    await flushPromises()

    expect(boxed).not.toHaveBeenCalled()
    expect(main.f.api.session.renamed).toHaveBeenCalledWith('/w/Assets/Scripts/AI/Enemy.cs', '/w/Assets/Scripts/AI/Foe.cs')
    expect(main.f.api.session.close).toHaveBeenCalledWith('tab:/w/Assets/Scripts/AI/Enemy.cs')
    expect(pop.f.api.session.renamed).not.toHaveBeenCalled()
  })

  it('edit the main window’s tab from the Inspector, change after change', async () => {
    const main = await open(false)
    const pop = await open(true)
    main.f.api.ide.activeId = pop.f.api.ide.activeId = 'tab:' + manifest
    await flushPromises()
    const v = await show(pop)
    const field = (value: string) => v.findAll<HTMLInputElement>('.properties input').find((i) => i.element.value === value)!

    const version = field('1.0.0')
    const name = field('com.acme.net')
    void version.setValue('1.1.0')
    void version.trigger('change')
    void name.setValue('com.acme.web')
    void name.trigger('change')
    await flushPromises()

    expect(texts['tab:' + manifest].doc.toString()).toBe('{\n  "name": "com.acme.web",\n  "version": "1.1.0"\n}\n')
    expect(pop.store.inspected?.text).toBe(texts['tab:' + manifest].doc.toString())
  })

  it('ask for a new script in the popup once', async () => {
    const main = await open(false)
    const pop = await open(true)
    pop.f.answers['script.kinds'] = () => []
    const v = await show(pop)

    command(main, 'csharp-new-script')
    await flushPromises()
    expect(v.find('form.new').exists()).toBe(true)
    expect(main.store.ui.newScriptDir).toBe('')
    await v.findAll('form.new button').at(-1)!.trigger('click')
    await flushPromises()
    expect(v.find('form.new').exists()).toBe(false)
  })
})
