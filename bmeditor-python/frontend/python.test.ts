import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import { Log, openWindow, places, store, type Project } from './api'
import activate, { ours } from './index'
import { deleteEnvironment, idle, interpreterItems, interpreterText, job, pickInterpreter, run } from './jobs'
import { functions, hotLines, layout, type Profile } from './profile'
import PythonPanel from './PythonPanel.vue'
import { fake, tab, type Fake } from './test/fake'
import { testsIn } from './testlens'
import { covers, tests } from './tests'

const project = (more: Partial<Project> = {}): Project => ({
  root: '/w',
  python: true,
  interpreter: { path: '/w/.venv/bin/python', version: '3.12.3', minor: '3.12', prefix: '/w/.venv', venv: true, pip: true, pytest: true, conda: false, kind: 'venv', local: true },
  manager: 'uv pip',
  configurations: [{ name: 'Current File', kind: 'file', target: '${file}', origin: 'found' }, { name: 'Web', kind: 'fastapi', target: 'main:app' }],
  selected: 'Web',
  requirements: ['requirements.txt'],
  missing: [],
  framework: 'pytest',
  running: '',
  job: '',
  changed: false,
  ...more,
})

const settle = async () => {
  for (let i = 0; i < 10; i++) await Promise.resolve()
  await nextTick()
}

async function start(kind = 'python', p = project(), prepare?: (f: Fake) => void): Promise<Fake> {
  const f = fake(kind, [tab('/w/app.py', 'python')])
  f.answers.project = () => p
  f.answers.packages = () => [{ name: 'idna', version: '3.6', summary: 'IDNA', requires: [], top: true }]
  f.answers.interpreters = () => ({ found: [p.interpreter], download: ['3.13'] })
  store.running = store.job = store.jobError = store.jobDone = ''
  store.jobLog = false
  store.debugging = store.wanted = store.docked = false
  store.question = store.notice = null
  localStorage.clear()
  prepare?.(f)
  activate(f.api)
  await settle()
  return f
}

const called = (f: Fake, method: string) => f.calls.filter((c) => c.method === method).map((c) => c.params)

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  HTMLCanvasElement.prototype.getContext = (() => null) as any
})

describe('the project', () => {
  it('is Python’s by its kind, or a folder of none with Python in it', async () => {
    await start('python')
    expect(ours()).toBe(true)
    await start('empty')
    expect(ours()).toBe(true)
    await start('empty', project({ python: false }))
    expect(ours()).toBe(false)
    await start('cpp')
    expect(ours()).toBe(false)
  })

  it('lists its configurations beside Debug, and runs the selected one after saving', async () => {
    const f = await start()
    const bar = f.registered[0].project!
    expect(bar.menu!.map((m) => [m.label, m.icon])).toEqual([['app.py (open file)', 'blank'], ['Web', 'check'], ['Packages', 'package'], ['More…', 'ellipsis']])
    const order: string[] = []
    ;(f.api.session as any).saveAll = async () => void order.push('save')
    f.answers.run = () => void order.push('run')
    await bar.run!.run()
    expect(order).toEqual(['save', 'run'])
    expect(called(f, 'run')).toEqual([{ name: 'Web', file: '/w/app.py' }])
  })

  it('debugs with the backend’s launch', async () => {
    const f = await start()
    f.answers.debugLaunch = () => ({ adapter: 'debugpy', args: {} })
    await (f.registered[0].project!.debug as any).run()
    expect(f.debugStarts).toEqual([{ adapter: 'debugpy', args: {} }])
  })

  it('offers a .venv where there is none, then does what was asked', async () => {
    const f = await start()
    f.api.ui.ask = async () => 'create'
    let made = false
    f.answers.createEnvironment = () => {
      made = true
      queueMicrotask(() => f.notify('py/job-end', { name: 'Create .venv', error: '' }))
    }
    f.answers.run = () => {
      if (!made) throw { code: 'NEED_ENV', message: 'none' }
    }
    await run()
    expect(called(f, 'run').length).toBe(2)
    expect(f.toasts).toEqual([])
  })

  it('sets a uv project up before it runs', async () => {
    const f = await start('python', project({ setup: true, manager: 'uv project', interpreter: null }))
    expect(f.toasts).toEqual(['This project’s packages are not installed yet'])
    const w = mount(PythonPanel)
    expect(w.text()).toContain('Set up')
    w.unmount()
    f.api.ui.ask = async () => 'sync'
    let made = false
    f.answers.sync = () => {
      made = true
      queueMicrotask(() => f.notify('py/job-end', { name: 'Sync', error: '' }))
    }
    f.answers.run = () => {
      if (!made) throw { code: 'NEED_SETUP', message: 'no .venv' }
    }
    await run()
    expect(called(f, 'run').length).toBe(2)
  })

  it('answers how a job ended and restarts the language server', async () => {
    const f = await start()
    f.answers.install = () => void queueMicrotask(() => f.notify('py/job-end', { name: 'Install x', error: 'uv failed' }))
    expect(await job('install', { names: ['x'] })).toBe(false)
    expect(f.toasts).toEqual(['Install x failed'])
    expect(f.lspRequests.map((r) => r.method)).toContain('bmeditor/restart')
  })

  it('installs what an import needs, asking only for a name it does not know', async () => {
    const f = await start()
    f.answers.install = () => void queueMicrotask(() => f.notify('py/job-end', { name: 'Install', error: '' }))
    f.api.ui.prompt = async () => ' acme-sdk '
    const fix = f.lspHandlers['python bmeditor/installPackage'][0]
    fix({ module: 'yaml', package: 'PyYAML' })
    await vi.waitFor(() => expect(f.toasts).toEqual(['PyYAML is installed']))
    fix({ module: 'acme', package: '' })
    await vi.waitFor(() => expect(f.toasts).toHaveLength(2))
    expect(called(f, 'install')).toEqual([{ names: ['PyYAML'] }, { names: ['acme-sdk'] }])
    f.api.ui.prompt = async () => null
    fix({ module: 'acme', package: '' })
    await settle()
    expect(called(f, 'install')).toHaveLength(2)
  })

  it('is busy while something runs', async () => {
    const f = await start()
    expect(idle()).toBe(true)
    f.notify('py/started', { what: 'run', title: 'x', command: 'python x' })
    expect(idle()).toBe(false)
    f.notify('py/exit', { what: 'run', code: 0, error: '' })
    expect(idle()).toBe(true)
  })
})

describe('the status bar', () => {
  it('shows the Python in use and changes it', async () => {
    const f = await start()
    const other = { ...project().interpreter!, path: '/usr/bin/python3', version: '3.13.1', venv: false, kind: 'system', local: false }
    f.answers.interpreters = () => ({ found: [project().interpreter, other] })
    f.answers.setInterpreter = () => null
    expect(interpreterText()).toBe('3.12.3 (.venv)')
    const items = await interpreterItems()
    expect(items.slice(0, 2).map((i) => [i.label, i.icon])).toEqual([['Python 3.12.3 (.venv)', 'check'], ['Python 3.13.1', 'blank']])
    await pickInterpreter('/usr/bin/python3')
    expect(called(f, 'setInterpreter')).toEqual([{ path: '/usr/bin/python3' }])
    f.answers.project = () => project({ interpreter: other })
    f.notify('py/changed', { environment: true })
    await settle()
    expect(interpreterText()).toBe('3.13.1')
    expect(f.lspRequests.map((r) => r.method)).toContain('bmeditor/restart')
  })
})

describe('the panel in a window of its own', () => {
  function windowed(f: Fake) {
    const open = ref(false)
    f.api.ui.popupOpen = () => open.value
    f.api.ui.openPopup = async () => void (open.value = true)
    f.api.ui.closePopup = async () => void (open.value = false)
    const shown: string[] = []
    f.api.ui.showPanel = (id) => void shown.push(id)
    f.answers.run = f.answers['ui.tell'] = f.answers['ui.did'] = () => null
    return { open, shown, label: () => f.registered[0].panels![0].label }
  }

  it('opens there by default, its tab gone meanwhile, until it is docked', async () => {
    let w!: ReturnType<typeof windowed>
    const f = await start('python', project(), (f) => (w = windowed(f)))
    expect(w.label()).toBe('Python')
    await run()
    await settle()
    expect([w.open.value, w.shown, w.label()]).toEqual([true, [], ''])
    f.notify('py/do', { id: '1', name: 'dock', args: ['packages'] })
    await vi.waitFor(() => expect(w.shown).toEqual(['python']))
    expect([w.open.value, w.label(), store.view]).toEqual([false, 'Python', 'packages'])
    await openWindow()
    await settle()
    expect([w.open.value, w.label()]).toEqual([true, ''])
  })

  it('has no tab in a project without Python, docked or not', async () => {
    const f = await start('cpp')
    expect(f.registered[0].panels![0].label).toBe('')
    f.answers.run = () => null
    await run({ file: '/w/tool.py' })
    expect(f.registered[0].panels![0].label).toBe('Python')
    f.registered[0].reset!()
    expect(f.registered[0].panels![0].label).toBe('')
  })

  it('leaves the bottom panel on another tab when its own goes', async () => {
    const f = await start('python', project(), (f) => {
      windowed(f)
      localStorage.setItem('bmeditor-python.docked', '1')
      ;(f.api.ide as any).panel = { tab: 'python' }
    })
    const ide = f.api.ide as any
    await settle()
    expect(ide.panel.tab).toBe('python')
    f.registered[0].reset!()
    ide.project = { kind: 'cpp' }
    await settle()
    expect(ide.panel.tab).toBe('problems')
  })

  it('opens from its tab, comes back when closed, and leaves the bottom panel as it was', async () => {
    let w!: ReturnType<typeof windowed>
    const f = await start('python', project(), (f) => {
      w = windowed(f)
      ;(f.api.ide as any).panel = { tab: 'terminal' }
    })
    const ide = f.api.ide as any
    expect(w.open.value).toBe(false)
    for (let i = 0; i < 2; i++) {
      expect(w.label()).toBe('Python')
      ide.panel.tab = 'python'
      await settle()
      expect([w.open.value, w.label(), ide.panel.tab]).toEqual([true, '', 'terminal'])
      w.open.value = false
      await settle()
    }
    expect(w.label()).toBe('Python')
  })

  it('asks in the window while it is open, and takes closing it for no', async () => {
    let w!: ReturnType<typeof windowed>
    const f = await start('python', project(), (f) => (w = windowed(f)))
    w.open.value = true
    f.answers.deleteEnvironment = () => null
    const i = project().interpreter!
    let done = deleteEnvironment(i)
    await settle()
    expect(called(f, 'ui.tell')).toContainEqual({ question: expect.objectContaining({ title: 'Delete .venv?' }) })
    f.notify('py/do', { id: '2', name: 'answer', args: ['yes'] })
    await done
    expect(called(f, 'deleteEnvironment')).toHaveLength(1)
    done = deleteEnvironment(i)
    await settle()
    w.open.value = false
    await done
    expect(called(f, 'deleteEnvironment')).toHaveLength(1)
  })

  it('does in the main window what the window asks, and answers', async () => {
    const f = await start()
    f.answers.run = () => null
    f.answers['ui.did'] = () => null
    f.notify('py/do', { id: '1', name: 'run', args: [{ name: 'Web' }] })
    await vi.waitFor(() => expect(called(f, 'ui.did')).toEqual([{ id: '1', result: null }]))
    expect(called(f, 'run')).toEqual([{ name: 'Web', file: '/w/app.py' }])
  })

  it('asks for what it missed, then follows by itself', async () => {
    const f = await start()
    f.notify('py/started', { what: 'run', title: 'Web', command: 'python x' })
    const main = fake('python')
    main.api.ui.inPopup = true
    main.answers.project = () => project()
    main.answers['ui.do'] = (a: any) => void queueMicrotask(() => main.notify('py/did', { id: a.id, result: a.name === 'snapshot' ? { view: 'run', running: 'run', title: 'Web', job: '', jobError: '', jobDone: '', jobLog: false, debugging: true, output: [{ id: 4, stream: 'stdout', text: 'before' }], jobOutput: [], tests: [], broken: [], collected: false, profile: null, question: { title: 'Install pytest?', message: [], actions: [{ id: 'install', label: 'Install pytest' }] } } : null }))
    activate(main.api)
    await vi.waitFor(() => expect(store.debugging).toBe(true))
    expect(idle()).toBe(false)
    main.notify('py/output', { stream: 'stdout', text: 'after\n' })
    const w = mount(PythonPanel)
    await settle()
    expect(w.text()).toContain('before')
    expect(w.text()).toContain('after')
    await w.findAll('button').find((b) => b.text() === 'Install pytest')!.trigger('click')
    expect(called(main, 'ui.do').at(-1)).toMatchObject({ name: 'answer', args: ['install'] })
    await run()
    expect(called(main, 'run')).toEqual([])
    expect(called(main, 'ui.do').map((a: any) => a.name)).toEqual(['snapshot', 'answer', 'run'])
    w.unmount()
  })
})

describe('tests', () => {
  it('keeps results by id and tells Problems of failures', async () => {
    const f = await start()
    f.answers.runTests = () => null
    await (f.registered[0].project!.test!.run as any)()
    const file = '/w/test_a.py'
    f.notify('py/test', { event: 'tests', tests: [{ id: `${file}::test_a[1]`, file, line: 3 }, { id: `${file}::T::test_b`, file, line: 9 }] })
    f.notify('py/test', { event: 'result', id: `${file}::test_a[1]`, outcome: 'failed', message: 'assert 1 == 2\nmore', line: 4 })
    f.notify('py/test', { event: 'result', id: `${file}::T::test_b`, outcome: 'passed' })
    f.notify('py/exit', { what: 'tests', code: 1, error: '' })
    expect(f.problems['python:tests']).toEqual([expect.objectContaining({ file, line: 4, message: 'test_a[1]: assert 1 == 2' })])
    expect(tests.all.get(`${file}::T::test_b`)?.outcome).toBe('passed')
  })

  it('knows a test’s parameters and a class’s tests', () => {
    expect(covers('/a.py::test_a', '/a.py::test_a[1]')).toBe(true)
    expect(covers('/a.py::test_a', '/a.py::test_ab')).toBe(false)
    expect(covers('C:\\a.py', 'C:/a.py::T::x')).toBe(true)
  })

  it('finds tests in the text, not in docstrings or other classes', () => {
    const text = `"""
def test_doc(): pass
"""
@mark
def test_a(): pass
class Helper:
    def test_no(self): pass
class TestB:
    x = 1
    async def test_c(self): pass
class D(unittest.TestCase):
    def test_e(self): pass
def helper(): pass
`
    expect(testsIn(text.split('\n'), 'p').map((t) => [t.id, t.line])).toEqual([
      ['p::test_a', 4],
      ['p::TestB', 8],
      ['p::TestB::test_c', 10],
      ['p::D', 11],
      ['p::D::test_e', 12],
    ])
  })
})

describe('output', () => {
  it('joins pieces, follows \\r and drops colours', () => {
    const log = new Log()
    log.add('stdout', 'name')
    log.add('stdout', '? \x1b[3')
    log.add('stdout', '1mred\x1b[0m\n 10%\r 20%')
    log.add('stdout', '\r100%\r\nend')
    expect(log.lines.map((l) => l.text)).toEqual(['name? red', '100%', 'end'])
  })

  it('finds the places a traceback names', () => {
    expect(places('  File "/w/a b.py", line 12, in x')[1]).toEqual({ text: 'File "/w/a b.py", line 12', file: '/w/a b.py', line: 12 })
    expect(places('tests/test_a.py:7: AssertionError')[0]).toMatchObject({ file: 'tests/test_a.py', line: 7 })
    expect(places('plain')).toEqual([{ text: 'plain' }])
  })
})

const cpu: Profile = {
  kind: 'cpu', title: 'app', seconds: 2, stopped: false, rate: 100, samples: 10, threads: 1,
  frames: [['<module>', '/w/app.py', 1], ['work', '/w/app.py', 3], ['dumps', '/usr/lib/python3.12/json/__init__.py', 183]],
  nodes: [[-1, 0, 0], [0, 1, 6], [1, 2, 1], [1, 1, 3]],
  lines: [[1, 4, 9, 9], [0, 9, 0, 10]],
}

describe('profile', () => {
  it('lays calls out under their callers', () => {
    const g = layout(cpu)
    expect([g.total, g.depth]).toEqual([10, 3])
    expect(g.blocks.find((b) => b.node === 1)).toMatchObject({ depth: 1, from: 0, size: 10 })
  })
  it('counts a function that calls itself once', () => {
    expect(functions(cpu)[0]).toEqual({ frame: 1, own: 9, all: 10 })
  })
  it('notes the lines of a file', () => {
    expect(hotLines(cpu, '/w/app.py').get(4)?.text).toBe('90.0%  1800 ms')
  })
})

describe('the panel', () => {
  it('shows an install on every page, and that it is done', async () => {
    const f = await start()
    store.view = 'packages'
    const w = mount(PythonPanel)
    f.notify('py/job', { name: 'Install requests' })
    f.notify('py/job-output', { stream: 'stderr', text: 'Downloading requests\n' })
    for (const view of ['run', 'tests', 'more', 'packages'] as const) {
      store.view = view
      await settle()
      expect(w.find('.job').text(), view).toContain('Install requestsDownloading requests')
    }
    expect(w.find('.log').text()).toContain('Downloading') // as it was before leaving the page
    expect(interpreterText()).toBe('Install requests…')
    f.answers.stopJob = () => null
    store.running = 'run'
    await settle()
    await w.find('.job').findAll('button').find((b) => b.text() === 'Stop')!.trigger('click')
    expect([called(f, 'stopJob').length, called(f, 'stop').length]).toEqual([1, 0])
    store.running = ''
    store.view = 'run'
    f.notify('py/job-end', { name: 'Install requests', error: '' })
    await settle()
    expect(w.find('.job').text()).toContain('Install requestsDone')
    f.notify('py/job', { name: 'Install x' })
    f.notify('py/job-end', { name: 'Install x', error: 'not found' })
    await settle()
    expect(w.find('.job').text()).toContain('not found')
    await w.findAll('button').find((b) => b.text() === 'Show log')!.trigger('click')
    expect([store.view, store.jobLog]).toEqual(['packages', true])
    w.unmount()
  })

  it('shows every tab', async () => {
    const f = await start('python', project({ missing: ['six'] }))
    f.answers.collectTests = () => null
    const w = mount(PythonPanel)
    const texts: Record<string, string> = { run: 'Run Web', more: 'Find slow code', packages: 'Not installed: six', environments: '.venv', tests: 'Run all', configurations: 'FastAPI', profile: 'Running process' }
    for (const [view, text] of Object.entries(texts)) {
      store.view = view as any
      await settle()
      expect(w.text(), view).toContain(text)
    }
    f.notify('py/profile', cpu)
    await settle()
    expect(w.text()).toContain('Your code')
    f.notify('py/profile', { kind: 'mem', title: 'm', seconds: 1, stopped: false, peak: 4096, end: 0, atPeak: [['/w/app.py', 4, 2048, 2]], atEnd: [] })
    await settle()
    expect(w.text()).toContain('app.py:4')
    expect(w.text()).toContain('50.0%')
    w.unmount()
  })

  it('has three everyday tabs, and the rest behind More', async () => {
    const f = await start('python', project({ configurations: [{ name: 'Current File', kind: 'file', target: '${file}', origin: 'found' }], selected: 'Current File' }))
    expect(f.registered[0].project!.menu!.map((m) => m.label)).toEqual(['Packages', 'More…'])
    store.view = 'run'
    const w = mount(PythonPanel)
    expect(w.findAll('[role=tab]').map((b) => b.text())).toEqual(['Run', 'Packages', 'Tests', 'More'])
    expect(w.text()).toContain('Run app.py (open file)')
    expect(w.find('select').exists()).toBe(false)
    await w.findAll('[role=tab]')[3].trigger('click')
    await w.findAll('button').find((b) => b.text().startsWith('Run options'))!.trigger('click')
    expect(store.view).toBe('configurations')
    expect(w.find('[aria-selected=true]').text()).toBe('More')
    await w.findAll('[role=tab]')[3].trigger('click')
    expect(store.view).toBe('more')
    w.unmount()
  })

  it('sets the level of warnings for the project', async () => {
    const f = await start()
    f.answers.setLevel = () => null
    store.view = 'more'
    const w = mount(PythonPanel)
    await w.find('select').setValue('off')
    expect(called(f, 'setLevel')).toEqual([{ level: 'off' }])
    w.unmount()
  })

  it('filters the packages by what is typed, and installs it', async () => {
    const f = await start()
    f.answers.install = () => void queueMicrotask(() => f.notify('py/job-end', { name: 'Install', error: '' }))
    store.view = 'packages'
    const w = mount(PythonPanel)
    await settle()
    await w.find('input').setValue('zzz')
    expect(w.text()).toContain('idna')
    await w.find('form').trigger('submit')
    await settle()
    expect(called(f, 'install')).toEqual([{ names: ['zzz'], dev: false }])
    w.unmount()
  })

  it('saves a new configuration and leaves the found ones out', async () => {
    const f = await start()
    f.answers.saveConfigurations = () => project()
    store.view = 'configurations'
    const w = mount(PythonPanel)
    await settle()
    await w.findAll('button').find((b) => b.text() === 'Add')!.trigger('click')
    await w.find('form').trigger('submit')
    await settle()
    expect((called(f, 'saveConfigurations')[0] as any).configurations.map((c: any) => c.name)).toEqual(['Web', 'New'])
    w.unmount()
  })
})
