import type { ExtensionAPI } from '../bmext/bmeditor'

// The editor's API, kept from activate for the components.
export let api: ExtensionAPI

export function setApi(a: ExtensionAPI) {
  api = a
}

export const panelId = 'plantuml-preview'

// Diagram is one @startuml block drawn as SVG; error and line say what in
// it PlantUML could not read, and where (from 0, in the file).
export interface Diagram {
  svg: string
  error?: string
  line: number
}
