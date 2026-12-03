import { beforeEach, describe, expect, it } from 'vitest'
import { setApi, store } from './api'
import { debug, listenJobs, problemKey, start } from './jobs'
import { fake, solution, type Fake } from './test/fake'

let f: Fake

beforeEach(() => {
  f = fake()
  setApi(f.api)
  store.workspace = solution()
  store.job = ''
  store.debugging = false
  store.debugger = 'gdb'
  listenJobs()
})

describe('jobs', () => {
  it('lists each problem once, and a linker’s only in Output', () => {
    // Arrange
    const warning = { file: '/w/Game/src/player.h', line: 4, col: 1, severity: 'warning' as const, message: 'conversion' }

    // Act
    f.notify('c/started', { what: 'build' })
    f.notify('c/problem', warning)
    f.notify('c/problem', warning)
    f.notify('c/problem', { file: '', line: 0, col: 0, severity: 'error', message: 'undefined reference to f' })

    // Assert
    expect(f.problems[problemKey]).toEqual([warning])
    expect(f.output).toContain('error: undefined reference to f')
  })

  it('clears the problems when the next job starts', () => {
    // Arrange
    f.notify('c/started', { what: 'build' })
    f.notify('c/problem', { file: '/w/a.c', line: 1, col: 1, severity: 'error', message: 'x' })

    // Act
    f.notify('c/started', { what: 'build' })

    // Assert
    expect(f.problems[problemKey]).toEqual([])
  })

  it('tells how a build ended', () => {
    // Arrange
    f.answers.build = () => null

    // Act
    f.notify('c/started', { what: 'build' })
    f.notify('c/exit', { what: 'build', error: 'exit status 2' })

    // Assert
    expect(f.toasts).toEqual(['Build failed'])
    expect(store.job).toBe('')
  })

  it('starts nothing while a job runs', async () => {
    // Arrange
    store.job = 'build'

    // Act
    const started = await start('rebuild')

    // Assert
    expect(started).toBe(false)
    expect(f.calls).toEqual([])
  })

  it('debugs after the build succeeds, with the backend’s launch', async () => {
    // Arrange
    const launch = { adapter: 'gdb', request: 'launch', args: { program: '/w/x64/Debug/Game' }, title: 'Game' }
    f.answers.build = () => {
      queueMicrotask(() => f.notify('c/exit', { what: 'build', error: '' }))
      return null
    }
    f.answers.debugLaunch = () => launch

    // Act
    await debug()

    // Assert
    expect(f.calls.map((c) => c.method)).toEqual(['build', 'debugLaunch'])
    expect(f.calls[0].params).toEqual({ target: 'Game' })
    expect(f.calls[1].params).toEqual({ target: '', adapter: 'gdb' })
    expect(f.debugStarts).toEqual([launch])
    expect(f.toasts).toEqual([]) // no "Build succeeded" before the debugger
  })

  it('does not debug a failed build', async () => {
    // Arrange
    f.answers.build = () => {
      queueMicrotask(() => f.notify('c/exit', { what: 'build', error: 'exit status 1' }))
      return null
    }

    // Act
    await debug()

    // Assert
    expect(f.calls.map((c) => c.method)).toEqual(['build'])
    expect(f.debugStarts).toEqual([])
    expect(f.toasts).toEqual(['Build failed'])
    expect(store.debugging).toBe(false)
  })
})
