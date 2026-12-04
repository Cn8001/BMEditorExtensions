import { describe, expect, it } from 'vitest'
import { tail } from './paths'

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
