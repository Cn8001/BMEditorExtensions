import { watch } from 'vue'
import type { ExtensionAPI, Tab } from '../bmext/bmeditor'
import { panelId, setApi } from './api'
import { plantuml } from './grammar'
import Panel from './Panel.vue'
import Preview from './Preview.vue'

const isPlantUml = (tab: Tab | undefined) => tab?.language === 'plantuml'

export default function activate(api: ExtensionAPI) {
  setApi(api)
  const previewTab = api.ui.previewTab
  api.register({
    languages: [{ id: 'plantuml', support: () => plantuml }],
    // BMEditor 0.1.12 shows the diagrams beside the text, with its Source,
    // Split and Preview buttons and Ctrl+Shift+V.
    previews: [{ id: 'plantuml', label: 'PlantUML', when: isPlantUml, component: Preview }],
    commands: [
      {
        id: 'plantuml-preview',
        label: 'PlantUML: Preview',
        icon: 'open-preview',
        when: () => isPlantUml(api.ui.activeTab()),
        run: () => (previewTab ? previewTab(api.ide.activeId, 'split') : api.ui.showPanel(panelId)),
      },
    ],
  })
  if (previewTab) return

  // An older editor: the diagrams go in the bottom panel, which has a
  // PlantUML tab only while a PlantUML file is the active tab.
  const panel = { id: panelId, label: 'PlantUML', component: Panel }
  watch(
    () => isPlantUml(api.ui.activeTab()),
    (on, was) => {
      if (on === was) return
      api.register({ panels: on ? [panel] : [] })
      if (on) {
        api.ui.showPanel(panelId)
        return
      }
      // The bottom panel showed the diagrams: it shows Problems instead.
      const bottom = api.ide.panel as { tab?: string } | undefined
      if (bottom?.tab === panelId) bottom.tab = 'problems'
    },
    { immediate: true },
  )
}
