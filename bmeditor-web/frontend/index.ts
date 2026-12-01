import { watch } from 'vue'
import { LanguageSupport, StreamLanguage } from '@codemirror/language'
import { css, less, sCSS } from '@codemirror/legacy-modes/mode/css'
import { xml } from '@codemirror/legacy-modes/mode/xml'
import type { ExtensionAPI } from '../bmext/bmeditor'
import { closeImage, images, openPath, openTab, panel, pick, setApi, viewer, panelId } from './api'
import { svelte, vue } from './sfc'
import { autoCloseTags } from './autoclose'
import ImagePanel from './ImagePanel.vue'

type Parser = Parameters<typeof StreamLanguage.define>[0]
const support = (parser: Parser, markup = false) => new LanguageSupport(StreamLanguage.define(parser), markup ? [autoCloseTags] : [])
const grammars = {
  css: support(css),
  scss: support(sCSS),
  less: support(less),
  svelte: support(svelte, true),
  vue: support(vue, true),
  svg: support(xml, true),
}

const imagePanel = { id: panelId, label: 'Image', component: ImagePanel }

// HTML is the editor's own, and JavaScript and TypeScript use the grammars
// it carries (bmext.json); this script adds the rest and the image panel.
export default function activate(api: ExtensionAPI) {
  setApi(api)
  // The panel is there from the start, so the editor gives it a place among
  // the bottom panel's tabs; the Image panel setting takes it away again.
  api.register({
    languages: Object.entries(grammars).map(([id, lang]) => ({ id, support: () => lang })),
    panels: [imagePanel],
    commands: [
      {
        id: 'web-open-image',
        label: 'Image: Open Image…',
        icon: 'file-media',
        when: () => panel.on,
        run: () => {
          api.ui.showPanel(panelId)
          pick.asked++
        },
      },
      {
        id: 'web-preview-svg',
        label: 'Image: Preview SVG',
        icon: 'eye',
        when: () => panel.on && api.ui.activeTab()?.language === 'svg',
        run: () => openTab(api.ide.activeId),
      },
    ],
  })

  const readSetting = async () => {
    try {
      panel.on = (await api.settings()).values.imagePanel !== 'false'
    } catch {
      // the last one
    }
  }
  const ready = readSetting()
  // Settings may have changed when it closes.
  watch(
    () => api.ide.settingsOpen,
    (open) => {
      if (!open) void readSetting()
    },
  )
  watch(
    () => panel.on,
    (on) => {
      api.register({ panels: on ? [imagePanel] : [] })
      if (on) {
        const tab = api.ui.activeTab()
        if (tab?.language === 'svg') openTab(tab.id, false)
        return
      }
      closeImage()
      // The bottom panel showed the Image panel: it shows Problems instead.
      const bottom = api.ide.panel as { tab?: string } | undefined
      if (bottom?.tab === panelId) bottom.tab = 'problems'
    },
  )

  // BMEditor opens text files only, so a click on an image in the Explorer
  // ends in its "Cannot open <path>" notice. That notice is taken as the
  // click: it is put away and the image shown here instead.
  const toasts = api.ide.toasts as { id: number; title: string }[]
  watch(
    () => toasts.length,
    () => {
      for (let i = toasts.length - 1; i >= 0; i--) {
        const path = /^Cannot open (.+)$/.exec(toasts[i].title)?.[1]
        if (!panel.on || !path || !images.test(path)) continue
        toasts.splice(i, 1)
        openPath(path)
      }
    },
  )

  // An SVG opens as code; the panel shows it beside, live, as it becomes
  // the active tab. That waits for the setting, so a panel that is off
  // does not open at the start.
  void ready.then(() =>
    watch(
      () => api.ui.activeTab(),
      (tab) => {
        if (panel.on && tab?.language === 'svg' && viewer.tabId !== tab.id) openTab(tab.id)
      },
      { immediate: true },
    ),
  )

  // An SVG in the panel follows its tab as it is edited.
  watch(
    () => viewer.tabId && api.session.tab(viewer.tabId)?.version,
    () => panel.on && viewer.tabId && openTab(viewer.tabId, false),
  )
}
