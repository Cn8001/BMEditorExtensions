import { describe, expect, it } from 'vitest'
import { shortName, tail } from './paths'

describe('tail', () => {
  it('keeps a path that fits', () => {
    expect(tail('Assets/Game.sln')).toBe('Assets/Game.sln')
  })

  it('cuts a long path from its start, at a folder, keeping the file name', () => {
    const got = tail('Assets/_Game/Scripts/Runtime/Combat/Game.Runtime.sln', 30)
    expect(got).toBe('…/Combat/Game.Runtime.sln')
    expect(got.length).toBeLessThanOrEqual(30)
    expect(tail('C:\\Users\\me\\Unity\\Shardfall\\Shardfall.sln', 24)).toBe('…\\Shardfall.sln')
  })

  it('cuts a long name with no folder in it from its start too', () => {
    const got = tail('A_very_long_solution_name_without_any_folders.sln', 20)
    expect(got).toBe('…out_any_folders.sln')
    expect(got.length).toBeLessThanOrEqual(20)
  })
})

describe('shortName', () => {
  it('keeps a name that fits', () => {
    expect(shortName('Game.Runtime', 20)).toBe('Game.Runtime')
  })

  it('drops leading parts, keeping the end that tells assemblies apart', () => {
    expect(shortName('Rapsodo.Golf.Gameplay.Runtime', 20)).toBe('…Gameplay.Runtime')
    expect(shortName('Rapsodo.Golf.Gameplay.Runtime', 20).length).toBeLessThanOrEqual(20)
  })

  it('cuts a last part that alone is too long', () => {
    const got = shortName('Company.AVeryLongAssemblyNameWithoutDots', 16)
    expect(got).toBe('…NameWithoutDots')
    expect(got.length).toBe(16)
  })
})
