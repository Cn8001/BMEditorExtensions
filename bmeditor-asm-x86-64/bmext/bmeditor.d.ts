import type { Extension } from '@codemirror/state'

export interface ExtensionAPI {
  register(contributions: {
    languages?: { id: string; support?: (tab: { path: string }) => Extension }[]
  }): void
}
