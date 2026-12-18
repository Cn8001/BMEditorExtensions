// The API a bmeditor extension's script gets: its default export is called
// with it once, when the editor starts.
//
//   export default function activate(api: ExtensionAPI) {
//     api.register({ panels: [...], commands: [...] })
//   }
//
// Kept in step with frontend/src/lib/extensionHost.ts in the editor; version
// says which shape this is.

import type { Component } from 'vue'
import type { EditorState, Extension, TransactionSpec } from '@codemirror/state'

export interface Tab {
  id: string
  path: string
  name: string
  language: string
  version: number // rises with every edit, and when a binary file changes on disk
  dirty: boolean // a binary editor sets it for what it has not saved
  binary?: boolean // not text: shown by an extension's binaryEditor (BMEditor 0.1.5 and later)
}

export interface Failure {
  code: string
  message: string
  line?: number
  col?: number
}

export interface Problem {
  file: string
  line: number
  col: number
  severity: 'error' | 'warning' | 'info'
  message: string
  source?: string
}

export interface Contributions {
  // Behaviour for a language the manifest declares: more editor support
  // (highlighting from the backend, completion), and hooks for its tabs.
  languages?: { id: string; support?: (tab: Tab) => Extension; changed?: (tab: Tab) => void; closed?: (tab: Tab) => void }[]
  // More editor support for every tab, whatever its language (BMEditor
  // 0.1.5 and later): inline completion, a gutter.
  editor?: (tab: Tab) => Extension
  panels?: { id: string; label: string; component: Component; busy?: () => boolean }[]
  // popups are views in a window of their own, which ui.openPopup opens
  // (BMEditor 0.1.7 and later): one the user moves anywhere, out of the
  // editor's window too. The window runs only this extension, with its own
  // state: what the view does to tabs, notices and Settings happens in the
  // main window, and ui.inPopup is true there.
  popups?: { id: string; title: string; component: Component; width?: number; height?: number }[]
  // previews render a tab beside or instead of its text, as the editor's
  // own Markdown, HTML and OpenAPI previews do: the Source, Split and
  // Preview buttons and Ctrl+Shift+V (BMEditor 0.1.12 and later). when picks
  // the tabs; the component gets the tab as a prop.
  previews?: { id: string; label: string; when: (tab: Tab) => boolean; component: Component }[]
  // sidebar adds views to the sidebar, each with a button in its switch
  // (BMEditor 0.1.5 and later). One with replaces: 'explorer' is another
  // view of the Explorer while when holds, beside its files, as Rider
  // offers a C# project's solution.
  sidebar?: { id: string; label: string; icon: string; component: Component; replaces?: 'explorer'; when?: () => boolean }[]
  toolbar?: Component // gets `compact` (0 to 3) as the top bar narrows
  // project is the top bar's Run and Debug group for a project the
  // extension serves, in place of Go's (BMEditor 0.1.6 and later). While it
  // matches, the extension's toolbar is not shown, so toolbar can stay for
  // older editors.
  project?: ProjectToolbar
  commands?: { id: string; label: string; kbd?: string; icon?: string; run: () => unknown; when?: () => boolean }[]
  keydown?: (e: KeyboardEvent) => boolean // true when handled
  shortcuts?: [label: string, keys: string][]
  reset?: () => void // the project closed or another opened
  // binaryEditor shows a file that is not text (BMEditor 0.1.5 and later;
  // images the editor shows itself): its component gets the tab as a
  // prop, and save, when there is one, runs on Ctrl+S and answers whether
  // it saved. A hex editor.
  binaryEditor?: { component: Component; save?: (tab: Tab) => Promise<boolean> }
  // explorerHide leaves a file or folder out of the Explorer (BMEditor 0.1.5
  // and later): one the project's tools generate, which nobody edits.
  explorerHide?: (entry: { name: string; path: string; isDir: boolean }) => boolean
  // formatOnSave says whether a tab of the extension's languages is
  // formatted through its language server before it is saved (BMEditor
  // 0.1.10 and later; Shift+Alt+F formats through the server in any case).
  formatOnSave?: (tab: Tab) => boolean
}

// DebugLaunch is a debug session the extension sets up from its own project
// model, such as a solution's configuration and startup project.
export interface DebugLaunch {
  adapter: string // a debugger the manifest declares, by its id
  request?: 'launch' | 'attach' // launch by default
  args: Record<string, unknown> // the launch or attach request's arguments, as the adapter takes them
  title?: string // names the session; the program's name by default
}

type Text = string | (() => string) // a getter follows the extension's state

// ProjectAction is a button of the project's group, or a row of its menu.
export interface ProjectAction {
  label: Text
  icon: Text // a codicon name
  title?: Text // the tooltip, or the row's detail in the menu
  run: () => unknown
  enabled?: () => boolean
}

// ProjectToolbar matches the open project by kind, when, or both.
export interface ProjectToolbar {
  kind?: string // a project kind, such as one the manifest declares
  when?: () => boolean
  label?: string // names the group, beside its logo
  logo?: string // a URL (base + file); the kind's icon when left out
  run?: ProjectAction // Ctrl+F5
  // debug left out keeps the editor's debugger, which picks one by the
  // file's language; false hides Debug.
  debug?: ProjectAction | false
  build?: ProjectAction // Ctrl+Shift+B
  test?: ProjectAction
  more?: ProjectAction[] // further buttons after Test
  menu?: ProjectAction[] // the arrow beside Debug
  stop?: { run: () => unknown; enabled: () => boolean } // the Stop button, Shift+F5
}

export interface MenuItem {
  id: string
  label?: string
  detail?: string
  icon?: string // a codicon name
  kbd?: string
  disabled?: boolean
  separator?: boolean
  heading?: boolean
  // action is a button at the row's end, such as delete, chosen by its own
  // id (BMEditor 0.1.5 and later).
  action?: { id: string; icon: string; title: string }
}

export type CancellablePromise<T> = Promise<T> & { cancel: () => void }

export interface ExtensionAPI {
  version: 1
  name: string
  base: string // URL prefix of the extension's own files
  register(c: Contributions): void
  // call runs a method of the extension's backend; a rejection carries a
  // Failure (read it with ui.failureOf). cancel() cancels it there too.
  call<T = unknown>(method: string, params?: unknown): CancellablePromise<T>
  on(method: string, fn: (params: any) => void): () => void // backend notifications
  settings(): Promise<{ values: Record<string, string>; secrets: Record<string, boolean> }>
  // saveSettings changes some of the extension's global settings and keeps
  // the rest (BMEditor 0.1.5 and later): a model picked from a menu.
  saveSettings?(values: Record<string, string>): Promise<void>
  session: {
    tab(id: string): Tab | undefined
    textOf(id: string): string
    stateOf(id: string): EditorState | undefined
    dispatchTo(id: string, spec: TransactionSpec): void
    reconfigureLanguage(language: string): void
    activate(id: string): void
    goto(line: number, col: number, length?: number): void
    // openFile opens a file in a tab, or switches to its tab, and goes to
    // pos when given. quiet leaves out the "Cannot open" notice on failure.
    openFile(path: string, pos?: { line: number; col: number; length?: number }, quiet?: boolean): Promise<void>
    // renamed moves the tabs on a file or folder the extension moved on
    // disk to where it went; close closes a tab, asking first if it has
    // changes not saved (a deleted file's: set its dirty false first).
    renamed?(from: string, to: string): void
    close?(id: string): Promise<boolean>
  }
  ide: { folder: string; activeId: string; tabs: Tab[]; settingsOpen: boolean; [key: string]: unknown }
  ui: {
    toast(kind: 'info' | 'error', title: string, detail?: string): void
    toastFailure(title: string, f: Failure): void
    failureOf(err: unknown): Failure
    setProblems(key: string, problems: Problem[]): void
    showPanel(id: string): void
    activeTab(): Tab | undefined
    openSettings(): void
    // output writes text, one line or several, to the extension's channel
    // in Output (stream info by default), where its backend's stderr goes
    // too; showOutput opens Output on that channel.
    output(text: string, stream?: 'info' | 'stdout' | 'stderr'): void
    showOutput(): void
    // Popups (BMEditor 0.1.7 and later): openPopup opens one, or brings it
    // to the front; popupOpen follows whether it is open. A reload of the
    // main window closes them.
    openPopup?(id: string): Promise<void>
    closePopup?(id: string): Promise<void>
    popupOpen?(id: string): boolean
    inPopup?: boolean
    // previewTab shows a tab that has a preview as source, split or preview
    // (BMEditor 0.1.12 and later): an older editor, which has no previews,
    // lacks it.
    previewTab?(id: string, view: 'edit' | 'split' | 'preview'): void
    // prompt asks for a line of text in the box the editor's Explorer asks
    // a new file's name in, and answers it, or null when dismissed; ask asks
    // a question with buttons, as its Delete does, and answers the id of the
    // button, or null (BMEditor 0.2.0 and later).
    prompt?(spec: { title: string; placeholder?: string; value?: string }): Promise<string | null>
    ask?(spec: { title: string; message: string[]; actions: { id: string; label: string; primary?: boolean }[] }): Promise<string | null>
  }
  paths: { relativeTo(root: string, path: string): string }
  components: {
    CodeView: Component // props: text, language ('sql' | 'json' | 'plain')
    // DropMenu (BMEditor 0.1.5 and later) is the top bar's menu: props
    // items: MenuItem[], align?, width?; emits select(id); its default slot
    // is the button.
    DropMenu?: Component
  }
  theme: { palette: Record<string, string> }
  // debug starts a session the extension describes (BMEditor 0.1.10 and
  // later). The debugger's prepare is skipped: build first. start answers
  // whether the session started.
  debug?: {
    start(launch: DebugLaunch): Promise<boolean>
    status(): 'idle' | 'starting' | 'running' | 'stopped'
  }
  // lsp reaches the language server that serves a language (BMEditor 0.1.10
  // and later). request sends one of the server's own requests after the
  // edits it has not seen; on hears its notifications, a copy of each, also
  // ones the editor drops (clangd's textDocument/inactiveRegions).
  lsp?: {
    request<T = unknown>(language: string, method: string, params?: unknown): Promise<T>
    on(language: string, method: string, fn: (params: any) => void): () => void
  }
}
