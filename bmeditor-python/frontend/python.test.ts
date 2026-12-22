import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { Log, places, store, type Project } from './api'
import activate, { ours } from './index'
import { idle, job, run } from './jobs'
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

async function start(kind = 'python', p = project()): Promise<Fake> {
  const f = fake(kind, [tab('/w/app.py', 'python')])
  f.answers.project = () => p
  f.answers.packages = () => [{ name: 'idna', version: '3.6', summary: 'IDNA', requires: [], top: true }]
  f.answers.interpreters = () => ({ found: [p.interpreter], download: ['3.13'] })
  store.running = store.job = store.jobError = ''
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
    expect(bar.menu!.slice(0, 2).map((m) => [m.label, m.icon])).toEqual([['Current File', 'blank'], ['Web', 'check']])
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
    expect(f.toasts).toEqual(['uv project without an environment'])
    const w = mount(PythonPanel)
    expect(w.text()).toContain('Set up with uv sync')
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
  it('shows every tab', async () => {
    const f = await start('python', project({ missing: ['six'] }))
    f.answers.collectTests = () => null
    const w = mount(PythonPanel)
    const texts: Record<string, string> = { run: 'Profile time', packages: 'Not installed: six', environments: '.venv', tests: 'Run all', configurations: 'FastAPI', profile: 'Running process' }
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
