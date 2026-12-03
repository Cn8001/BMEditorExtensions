import { type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import { EditorState, type Extension } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import type { Tab } from '../bmext/bmeditor'
import { api, store } from './api'
import { inactiveRegions } from './inactive'

interface HeaderSuggestion {
  label: string
  detail: string
  type: string
}

// headerCompletion offers #include names from the backend, only while
// clangd is missing: clangd completes them itself, and two lists for one
// word would show twice.
export async function headerCompletion(ctx: CompletionContext): Promise<CompletionResult | null> {
  if (store.clangd) return null
  const line = ctx.state.doc.lineAt(ctx.pos)
  const before = line.text.slice(0, ctx.pos - line.from)
  const match = /#\s*include\s*([<"])([^>"\n]*)$/.exec(before)
  if (!match) return null
  const prefix = match[2]
  const from = ctx.pos - prefix.length
  const close = match[1] === '<' ? '>' : '"'
  const hasClose = ctx.state.doc.sliceString(ctx.pos, ctx.pos + 1) === close
  const tab = api.ui.activeTab()
  try {
    const options = await api.call<HeaderSuggestion[]>('headers', { file: tab?.path ?? '', prefix, angled: match[1] === '<' })
    return {
      from,
      options: options.map((item) => ({
        label: item.label,
        detail: item.detail,
        type: item.type,
        apply(view: EditorView) {
          view.dispatch({
            changes: { from, to: ctx.pos, insert: item.label + (hasClose ? '' : close) },
            selection: { anchor: from + item.label.length },
          })
        },
      })),
      validFor: /^[\w./-]*$/,
    }
  } catch {
    return null
  }
}

const includes: Extension = EditorState.languageData.of(() => [{ autocomplete: headerCompletion }])

export const languageIds = ['c', 'cpp'] as const

export function isCFamily(tab: Tab | undefined): boolean {
  return !!tab && (languageIds as readonly string[]).includes(tab.language)
}

const support = (): Extension => [includes, inactiveRegions]

export const languages = languageIds.map((id) => ({ id, support }))
