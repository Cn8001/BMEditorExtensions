import { type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import { EditorState, type Extension } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { api, type Entry } from './api'

interface HeaderSuggestion {
  label: string
  detail: string
  type: string
}

async function headerCompletion(ctx: CompletionContext): Promise<CompletionResult | null> {
  const line = ctx.state.doc.lineAt(ctx.pos)
  const before = line.text.slice(0, ctx.pos - line.from)
  const match = /#\s*include\s*([<"])([^>"\n]*)$/.exec(before)
  if (!match) return null
  const prefix = match[2]
  const from = ctx.pos - prefix.length
  const close = match[1] === '<' ? '>' : '"'
  const rest = ctx.state.doc.sliceString(ctx.pos)
  const hasClose = rest.startsWith(close)
  const tab = api.ui.activeTab()
  try {
    const options = await api.call<HeaderSuggestion[]>('headers', {
      file: tab?.path ?? '',
      prefix,
      angled: match[1] === '<',
    })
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
  } catch (err) {
    const failure = api.ui.failureOf(err)
    api.ui.output(`Header completion: ${failure.message}`, 'stderr')
    return null
  }
}

const includeExtension: Extension = EditorState.languageData.of(() => [{ autocomplete: headerCompletion }])

export const cLanguage = { id: 'c', support: () => includeExtension }

export function hasCFiles(entries: Entry[]): boolean {
  return entries.some((entry) => entry.dir ? hasCFiles(entry.files ?? []) : /\.(c|h|inc)$/i.test(entry.name))
}
