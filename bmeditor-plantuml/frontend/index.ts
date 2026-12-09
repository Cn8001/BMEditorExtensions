import { watch } from 'vue'
import type { ExtensionAPI, Tab } from '../bmext/bmeditor'
import { panelId, popupId, setApi, settings, type Place } from './api'
import { follow } from './follow'
import { plantuml } from './grammar'
import Panel from './Panel.vue'
import Preview from './Preview.vue'
import Window from './Window.vue'
import { viewButton } from './viewButton'

const isPlantUml = (tab: Tab | undefined) => tab?.language === 'plantuml'
const places: Place[] = ['editor', 'panel', 'popup', 'off']
let show = () => {}
const label: Record<Place, string> = { editor: 'In the editor', panel: 'Bottom panel', popup: 'Window', off: 'Nowhere' }

export default function activate(api: ExtensionAPI) {
  setApi(api)
  // The tab's own view button, for when the editor's are not there.
  const button = viewButton({
    shown: () => settings.read && settings.place !== 'off' && settings.place !== 'editor',
    title: () => (settings.place === 'popup' ? 'Show the diagrams in their window' : 'Show the diagrams in the bottom panel') + ' (Ctrl+Shift+V)',
    click: () => show(),
  })
  api.register({
    languages: [{ id: 'plantuml', support: () => (api.ui.inPopup ? plantuml : [plantuml, button]) }],
    popups: [{ id: popupId, title: 'PlantUML', component: Window, width: 720, height: 640 }],
  })
  // The window runs only its view; the main window draws for it.
  if (api.ui.inPopup) return

  // What this editor can do: previews of extensions came in 0.1.12,
  // windows of their own in 0.1.7.
  const can: Record<Place, boolean> = { editor: !!api.ui.previewTab, panel: true, popup: !!api.ui.openPopup, off: true }
  const needs: Partial<Record<Place, string>> = { editor: '0.1.12', popup: '0.1.7' }

  // Settings shows the Show diagrams of this editor: with In the editor
  // from 0.1.12, without it before. The previews setting, which Settings
  // never shows, says which; it changes when the editor does.
  const key = can.editor ? 'place' : 'placeClassic'
  void api.settings().then((s) => {
    const want = can.editor ? 'yes' : ''
    if ((s.values.previews ?? '') !== want) void api.saveSettings?.({ previews: want })
  })

  // A window in an editor before 0.1.7 is refused: chosen in Settings, it
  // goes back to the place before, and a notice says why.
  let chosen: Place | '' = ''
  const readSetting = async () => {
    let value: Place = can.editor ? 'editor' : 'panel'
    try {
      const v = (await api.settings()).values[key] as Place
      if (places.includes(v)) value = v
    } catch {
      // the last one
    }
    if (!can[value] && chosen && chosen !== value) {
      api.ui.toast('error', `${label[value]} needs BMEditor ${needs[value]}`, `PlantUML stays at ${label[chosen].toLowerCase()}.`)
      void api.saveSettings?.({ [key]: chosen })
      value = chosen
    }
    chosen = value
    settings.place = can[value] ? value : 'panel'
    settings.read = true
  }
  void readSetting()
  watch(
    () => api.ide.settingsOpen,
    (open) => {
      if (!open) void readSetting()
    },
  )

  const active = () => {
    const t = api.ui.activeTab()
    return isPlantUml(t) ? t : undefined
  }

  // In the editor: the Source, Split and Preview buttons and Ctrl+Shift+V.
  const preview = { id: 'plantuml', label: 'PlantUML', when: isPlantUml, component: Preview }
  const panel = { id: panelId, label: 'PlantUML', component: Panel }
  let windowClosed = false // closed by hand: it does not open again by itself
  let drawer: ReturnType<typeof follow> | null = null

  show = () => {
    const tab = active()
    if (!tab) return
    if (settings.place === 'editor') api.ui.previewTab?.(tab.id, 'split')
    else if (settings.place === 'panel') api.ui.showPanel(panelId)
    else if (settings.place === 'popup') {
      windowClosed = false
      void api.ui.openPopup?.(popupId)
    }
  }
  api.register({
    commands: [
      {
        id: 'plantuml-preview',
        label: 'PlantUML: Preview',
        icon: 'open-preview',
        when: () => settings.place !== 'off' && !!active(),
        run: () => show(),
      },
    ],
    // Ctrl+Shift+V, where the editor does not take it for its own preview.
    keydown: (e) => {
      if (!(e.ctrlKey || e.metaKey) || !e.shiftKey || e.key.toLowerCase() !== 'v') return false
      if (!active() || settings.place === 'off' || settings.place === 'editor') return false
      show()
      return true
    },
  })

  watch(
    () => [settings.read, settings.place, active()?.id ?? ''] as const,
    ([read, place, tabId], old) => {
      if (!read) return
      const placeChanged = !old || old[1] !== place || !old[0]
      if (placeChanged) {
        api.register({ previews: place === 'editor' ? [preview] : [] })
        if (place !== 'popup') {
          drawer?.stop()
          drawer = null
          if (api.ui.popupOpen?.(popupId)) void api.ui.closePopup?.(popupId)
        }
      }

      // The bottom panel has a PlantUML tab only while a PlantUML file is
      // the active tab.
      const inPanel = place === 'panel' && !!tabId
      const hadPanel = !!old && old[1] === 'panel' && !!old[2]
      if (inPanel !== hadPanel || placeChanged) {
        api.register({ panels: inPanel ? [panel] : [] })
        if (inPanel) api.ui.showPanel(panelId)
        else {
          // The bottom panel showed the diagrams: it shows Problems instead.
          const bottom = api.ide.panel as { tab?: string } | undefined
          if (bottom?.tab === panelId) bottom.tab = 'problems'
        }
      }

      // The window shows the last PlantUML file's diagrams; it opens when
      // one becomes the active tab, unless it was closed by hand.
      if (place === 'popup') {
        drawer ??= follow(active, true)
        if (tabId && (placeChanged || old?.[2] !== tabId) && !windowClosed && !api.ui.popupOpen?.(popupId)) void api.ui.openPopup?.(popupId)
      }
    },
    { immediate: true },
  )
  // A window the user closes stays closed until PlantUML: Preview.
  watch(
    () => api.ui.popupOpen?.(popupId) ?? false,
    (open, was) => {
      if (was && !open && settings.place === 'popup') windowClosed = true
    },
  )
}
