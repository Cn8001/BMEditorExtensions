import { type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import { cppLanguage } from '@codemirror/lang-cpp'
import { HighlightStyle, LanguageSupport, syntaxHighlighting } from '@codemirror/language'
import { EditorState, Prec, type Extension } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { styleTags, tags as t } from '@lezer/highlight'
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

export const languageIds = ['c', 'cpp', 'c-header', 'cpp-header'] as const

export function isCFamily(tab: Tab | undefined): boolean {
  return !!tab && (languageIds as readonly string[]).includes(tab.language)
}

// grammar is Lezer's C++ grammar, for C too, over the one the manifest
// names (the editor's stream-mode clike), which outranks it. The stream
// mode coloured little (no calls, no declarations, no types it was not
// told of) and offered its keywords wherever a word was typed: in
// comments, in strings, and among a struct's members after "p.", beside
// clangd's list. Lezer's grammar offers nothing, so clangd's list is the
// whole list, as gopls' is for Go; and it folds and indents by the syntax.
let grammar: Extension | null = null

// The tags the editor's style leaves plain, which C++ has and Go does not:
// const, static, virtual; this; a macro's name; an escape in a string.
function cppColours(): Extension {
  const p = api.theme.palette
  return syntaxHighlighting(
    HighlightStyle.define([
      { tag: [t.modifier, t.self], color: p.keyword },
      { tag: t.special(t.name), color: p.constant },
      { tag: t.escape, color: p.number },
    ]),
  )
}

// Lezer names a function only when its name stands alone, so a method
// defined outside its class (void AShardGameMode::OnTick()) and one
// declared in it (void OnTick() override;) stayed plain text.
const methods = styleTags({
  'FunctionDeclarator/ScopedIdentifier/Identifier FunctionDeclarator/ScopedIdentifier/DestructorName': t.function(t.definition(t.variableName)),
  'FunctionDeclarator/FieldIdentifier FunctionDeclarator/DestructorName': t.function(t.definition(t.propertyName)),
})

const support = (): Extension => {
  grammar ??= [Prec.high(new LanguageSupport(cppLanguage.configure({ props: [methods] }))), cppColours()]
  return [grammar, includes, inactiveRegions]
}

export const languages = languageIds.map((id) => ({ id, support }))
