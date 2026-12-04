import { describe, expect, it } from 'vitest'
import { CompletionContext, type CompletionResult, type CompletionSource } from '@codemirror/autocomplete'
import { LanguageSupport, StreamLanguage, ensureSyntaxTree } from '@codemirror/language'
import { EditorState } from '@codemirror/state'
import { unityCompletion } from './completion'
import { csharp } from './grammar'

// The Unity messages and the snippets open where a member or a statement
// starts, and never in a comment or a string, where a line can start with
// a word just as well.

const doc = `using UnityEngine;

public class Player : MonoBehaviour
{
    /*
    Upd
    */
    private string note = @"
for
";
    Upd
    void Start()
    {
        for
        // for
    }
}
`

async function offered(marker: string, nth = 0): Promise<string[]> {
  let pos = -1
  for (let i = 0; i <= nth; i++) pos = doc.indexOf(marker, pos + 1)
  pos += marker.length
  const state = EditorState.create({ doc, extensions: [new LanguageSupport(StreamLanguage.define(csharp)), unityCompletion] })
  ensureSyntaxTree(state, doc.length, 5000)
  const cx = new CompletionContext(state, pos, false)
  const labels: string[] = []
  for (const source of state.languageDataAt<CompletionSource>('autocomplete', pos)) {
    const r = (await source(cx)) as CompletionResult | null
    for (const o of r?.options ?? []) labels.push(o.label)
  }
  return labels
}

describe('Unity and snippet completion', () => {
  it('offers Unity’s messages and the snippets where code starts', async () => {
    expect(await offered('    Upd', 1)).toContain('Update')
    expect(await offered('        for')).toContain('for')
  })

  it('offers nothing in a block comment or a verbatim string', async () => {
    expect(await offered('    Upd')).toEqual([])
    expect(await offered('\nfor')).toEqual([])
  })
})
