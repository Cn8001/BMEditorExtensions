import type { ExtensionAPI } from '../bmext/bmeditor'
import { defineComponent, h, onUnmounted, ref } from 'vue'
import { assembly } from './language'

const popupId = 'asm-lsp-download'
let api: ExtensionAPI

const setupPopup = defineComponent({
  setup() {
    const busy = ref(false)
    const progress = ref({ downloaded: 0, total: 0 })
    const stopListening = api.on('asm/downloadProgress', (p: { downloaded: number; total: number }) => {
      progress.value = p
    })
    onUnmounted(stopListening)
    const accept = async () => {
      busy.value = true
      progress.value = { downloaded: 0, total: 0 }
      try {
        await api.call('asm/download')
        const finalBytes = progress.value.total || progress.value.downloaded
        progress.value = { downloaded: finalBytes, total: finalBytes }
        api.ui.toast('info', 'Assembly language server installed', 'asm-lsp 0.10.1 is ready.')
        await api.ui.closePopup?.(popupId)
      } catch (err) {
        api.ui.toast('error', 'Could not install asm-lsp', api.ui.failureOf(err).message)
      } finally {
        busy.value = false
      }
    }
    const decline = () => void api.ui.closePopup?.(popupId)
    return () => {
      const percent = progress.value.total > 0
        ? Math.min(100, Math.floor(progress.value.downloaded / progress.value.total * 100))
        : 0
      const progressText = progress.value.total > 0
        ? `${formatBytes(progress.value.downloaded)} of ${formatBytes(progress.value.total)} (${percent}%)`
        : progress.value.downloaded > 0
          ? `${formatBytes(progress.value.downloaded)} downloaded`
          : 'Preparing download…'

      return h('div', { style: 'display:grid;gap:16px;padding:20px;max-width:420px;' }, [
        h('div', { style: 'font-size:16px;font-weight:600;' }, 'Enable assembly language features?'),
        h('div', null, 'Download asm-lsp 0.10.1 (about 3 MB) to provide NASM/GAS completion, hover, diagnostics and navigation?'),
        busy.value
          ? h('div', { style: 'display:grid;gap:6px;' }, [
              h('div', {
                role: 'progressbar',
                'aria-valuemin': 0,
                'aria-valuemax': 100,
                'aria-valuenow': progress.value.total > 0 ? percent : null,
                style: 'height:8px;border-radius:4px;background:var(--vscode-editorWidget-background,#333);overflow:hidden;',
              }, [
                h('div', {
                  'aria-hidden': true,
                  style: `height:100%;width:${progress.value.total > 0 ? percent : 12}%;background:#3794ff;transition:width 120ms linear;`,
                }),
              ]),
              h('div', { style: 'font-size:12px;opacity:.8;' }, progressText),
            ])
          : null,
        h('div', { style: 'display:flex;justify-content:flex-end;gap:8px;' }, [
          h('button', { disabled: busy.value, onClick: decline }, 'Not now'),
          h('button', { disabled: busy.value, onClick: accept }, busy.value ? 'Downloading…' : 'Download and enable'),
        ]),
      ])
    }
  },
})

export default function activate(api: ExtensionAPI) {
  setApi(api)
  api.register({
    languages: [assembly],
    popups: [{ id: popupId, title: 'Assembly language server', component: setupPopup, width: 460, height: 220 }],
  })
  void checkServer()
}

function setApi(editor: ExtensionAPI) {
  api = editor
}

async function checkServer() {
  try {
    const status = await api.call<{ installed: boolean; reason: string }>('asm/status')
    if (!status.installed && api.ui.openPopup) await api.ui.openPopup(popupId)
  } catch {
    // The bundled backend or server can still be used without this first-run prompt.
  }
}

function formatBytes(bytes: number): string {
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}
