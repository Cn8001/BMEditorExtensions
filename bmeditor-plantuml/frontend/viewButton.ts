import { watchEffect } from 'vue'
import { ViewPlugin, type EditorView } from '@codemirror/view'

// The view button of a PlantUML tab, at its top right where the editor
// puts its Source, Split and Preview buttons. It is there while those are
// not: in an editor older than 0.1.12, or with the diagrams in the bottom
// panel or a window. A click shows them where the setting says.

export interface ViewButton {
  shown: () => boolean // the button is wanted
  title: () => string
  click: () => void
}

export function viewButton(b: ViewButton) {
  return ViewPlugin.fromClass(
    class {
      group: HTMLDivElement
      stop: () => void
      constructor(view: EditorView) {
        this.group = document.createElement('div')
        this.group.className = 'puml-modes'
        const button = document.createElement('button')
        button.className = 'icon-btn'
        button.innerHTML = '<i class="codicon codicon-open-preview"></i>'
        button.addEventListener('mousedown', (e) => e.preventDefault()) // the text keeps the focus
        button.addEventListener('click', () => b.click())
        this.group.appendChild(button)
        view.dom.appendChild(this.group)
        this.stop = watchEffect(() => {
          this.group.hidden = !b.shown()
          button.title = b.title()
          button.setAttribute('aria-label', b.title())
        })
      }
      destroy() {
        this.stop()
        this.group.remove()
      }
    },
  )
}
