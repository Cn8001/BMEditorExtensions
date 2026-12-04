import { describe, expect, it } from 'vitest'
import { expandable, kids, openDeferred, pathTo, rows, solutionTree, type Node, fileImage } from './tree'
import { solution } from './test/fake'
import manifest from '../bmext.json'

const labels = (ns: Node[]) => ns.map((n) => n.label)

describe('solutionTree', () => {
  it('shows the solution as Visual Studio does, folders first', () => {
    // Arrange
    const ws = solution()

    // Act
    const root = solutionTree(ws)

    // Assert
    expect(root.label).toBe("Solution 'Game'")
    expect(root.detail).toBe('3 projects')
    expect(labels(kids(root))).toEqual(['Libs', 'Broken', 'Game'])
  })

  it('makes a project’s files only when it opens, and joins lone filters', () => {
    // Arrange
    const game = kids(solutionTree(solution())).find((n) => n.label === 'Game')!

    // Act
    const before = game.children
    const filters = kids(game)

    // Assert
    expect(before).toBeUndefined()
    expect(labels(filters)).toEqual(['Header Files', 'Source Files'])
    const source = filters[1]
    expect(labels(kids(source))).toEqual(['engine/render', 'main.cpp'])
    expect(game.icon).toBe('terminal')
    expect(game.target).toBe('Game')
  })

  it('reads a deferred project’s files when it opens, as Unreal’s engine', async () => {
    // Arrange
    const ws = solution()
    ws.solution!.items.push({ kind: 'project', name: 'UE5', path: '/ue/UE5.vcxproj', deferred: true, project: { id: '', type: 'Makefile', built: false } })
    const engine = kids(solutionTree(ws)).find((n) => n.label === 'UE5')!
    const seen: string[][] = []
    let fail = true
    const load = async () => {
      if (fail) throw new Error('could not read UE5.vcxproj')
      return [{ kind: 'filter' as const, name: 'Source', children: [{ kind: 'file' as const, name: 'Core.cpp', path: '/ue/Core.cpp' }] }]
    }
    const spins: boolean[] = []
    const changed = () => {
      seen.push(labels(kids(engine)))
      spins.push(kids(engine).some((n) => n.spin))
    }

    // Act
    const before = { expandable: expandable(engine), found: pathTo(solutionTree(ws), '/ue/Core.cpp') }
    await openDeferred(engine, load, changed)
    const failed = labels(kids(engine))
    fail = false
    await openDeferred(engine, load, changed)

    // Assert
    expect(before).toEqual({ expandable: true, found: null })
    expect(failed).toEqual(['could not read UE5.vcxproj'])
    expect(seen).toEqual([['Loading…'], ['could not read UE5.vcxproj'], ['Loading…'], ['Source']])
    expect(spins).toEqual([true, false, true, false]) // the loading row's icon turns
    expect(engine.files).toBe('/ue/core.cpp')
    expect(labels(kids(kids(engine)[0]))).toEqual(['Core.cpp'])
  })

  it('marks a project it could not read', () => {
    // Arrange + Act
    const broken = kids(solutionTree(solution())).find((n) => n.label === 'Broken')!

    // Assert
    expect(broken.kind).toBe('error')
    expect(broken.detail).toBe('cannot read')
  })

  it('names a CMake project not configured yet', () => {
    // Arrange
    const ws = { ...solution(), system: 'cmake', state: 'unconfigured' as const }

    // Act
    const root = solutionTree(ws)

    // Assert
    expect(root.label).toBe('Game')
    expect(root.detail).toBe('not configured')
  })
})

describe('rows', () => {
  it('shows open nodes only', () => {
    // Arrange
    const root = solutionTree(solution())

    // Act
    const shut = rows(root, new Set(), '')
    const opened = rows(root, new Set([root.id]), '')

    // Assert
    expect(shut.map((r) => r.node.label)).toEqual(["Solution 'Game'"])
    expect(opened.map((r) => [r.node.label, r.depth])).toEqual([
      ["Solution 'Game'", 0],
      ['Libs', 1],
      ['Broken', 1],
      ['Game', 1],
    ])
  })

  it('filters to the files that match and what holds them, open', () => {
    // Arrange
    const root = solutionTree(solution())
    const core = () => kids(kids(root)[0])[0]

    // Act
    const found = rows(root, new Set(), 'draw')

    // Assert
    expect(found.map((r) => r.node.label)).toEqual(["Solution 'Game'", 'Game', 'Source Files', 'engine/render', 'draw.cpp'])
    expect(core().lazy).toBeDefined() // a project without a match is not made
  })
})

describe('pathTo', () => {
  it('finds the nodes above a file, whatever its case', () => {
    // Arrange
    const root = solutionTree(solution())

    // Act
    const ids = pathTo(root, '/W/Game/src/Player.H')
    const none = pathTo(root, '/w/nowhere.cpp')

    // Assert
    expect(ids).toHaveLength(4)
    expect(ids![ids!.length - 1]).toContain('player.h')
    expect(none).toBeNull()
  })
})

describe('file icons', () => {
  it('are the languages’ own, for every extension the manifest gives them', () => {
    // Arrange
    const languages: { extensions: string[]; icon: string }[] = manifest.languages

    // Act + Assert
    for (const l of languages) {
      for (const ext of l.extensions) expect(fileImage('a' + ext), ext).toBe(l.icon)
    }
    expect(fileImage('Makefile')).toBeUndefined()
    expect(fileImage('notes.txt')).toBeUndefined()
    expect(fileImage('MAIN.CPP')).toBe('cpp.svg')
  })
})
