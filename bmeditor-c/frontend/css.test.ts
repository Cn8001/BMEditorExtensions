import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import postcss from 'postcss'
import { describe, expect, it } from 'vitest'

// The built stylesheet is global in the editor: every rule must be the
// extension's own, and nothing may sit over the editor's menus and
// dialogs (z-index 40 and up) or cover the window.
const path = resolve(__dirname, '../dist/frontend/style.css')

describe.runIf(existsSync(path))('style.css', () => {
  const root = postcss.parse(readFileSync(path, 'utf8'))

  it('styles only the extension’s own elements', () => {
    const bad: string[] = []
    root.walkRules((rule) => {
      if (rule.parent?.type === 'atrule' && /keyframes/i.test((rule.parent as postcss.AtRule).name)) return
      for (const s of rule.selectors) if (!/\.bmx-c(-[\w-]+)?\b/.test(s)) bad.push(s)
    })
    expect(bad).toEqual([])
  })

  it('stays under the editor’s menus and never covers the window', () => {
    const bad: string[] = []
    root.walkDecls((d) => {
      if (d.prop === 'z-index' && Number(d.value) > 39) bad.push(`${d.parent && (d.parent as postcss.Rule).selector}: z-index ${d.value}`)
      if (d.prop === 'position' && d.value.trim() === 'fixed') bad.push(`${(d.parent as postcss.Rule).selector}: position fixed`)
    })
    expect(bad).toEqual([])
  })

  it('has no rules for the page itself', () => {
    const bad: string[] = []
    root.walkRules((rule) => {
      for (const s of rule.selectors) if (/(^|[\s>+~,])(:root|html|body|\*)(?=$|[\s.:[>+~])/.test(s)) bad.push(s)
    })
    expect(bad).toEqual([])
  })

  // A tree row has its node's kind as a class (row filter, row file): a
  // rule on .filter alone shrank every folder's row to the search box's
  // width, its name cut away.
  it('styles a tree row only as a row', () => {
    const kinds = ['solution', 'folder', 'project', 'filter', 'file', 'error']
    const bad: string[] = []
    root.walkRules((rule) => {
      for (const s of rule.selectors) {
        const last = s.trim().split(/[\s>+~]+/).pop() ?? ''
        for (const kind of kinds) if (new RegExp(`\\.${kind}(?![\\w-])`).test(last) && !/\.row\b/.test(last)) bad.push(s)
      }
    })
    expect(bad).toEqual([])
  })
})
