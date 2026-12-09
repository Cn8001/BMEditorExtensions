import { reactive } from 'vue'
import type { ExtensionAPI } from '../bmext/bmeditor'

// The editor's API, kept from activate for the components.
export let api: ExtensionAPI

export function setApi(a: ExtensionAPI) {
  api = a
}

export const panelId = 'plantuml-preview'
export const popupId = 'diagrams'

// Diagram is one @startuml block drawn as SVG; error and line say what in
// it PlantUML could not read, and where (from 0, in the file).
export interface Diagram {
  svg: string
  error?: string
  line: number
}

// Drawing is what a view shows: a file's diagrams, or why they could not
// be drawn (the last good ones stay, under it).
export interface Drawing {
  path: string
  name: string
  diagrams: Diagram[]
  failure: string
  busy: boolean
}

export const emptyDrawing = (): Drawing => ({ path: '', name: '', diagrams: [], failure: '', busy: false })

// Where the diagrams show, from the Show diagrams setting: in the editor
// beside the text (BMEditor 0.1.12; older editors use the panel), in the
// bottom panel, in a window of their own, or nowhere.
export type Place = 'editor' | 'panel' | 'popup' | 'off'
export const settings = reactive({ place: 'editor' as Place, read: false })
