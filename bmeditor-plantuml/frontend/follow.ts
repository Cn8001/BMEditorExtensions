import { effectScope, reactive, watch } from 'vue'
import type { Tab } from '../bmext/bmeditor'
import { api, emptyDrawing, type Diagram, type Drawing } from './api'

// follow draws the tab tab() gives, again after each pause in typing, until
// stop. Errors go to Problems on their lines. share also hands each
// drawing to the backend, which passes it to the PlantUML window.
export function follow(tab: () => Tab | undefined, share = false): { drawing: Drawing; stop: () => void } {
  const drawing = reactive(emptyDrawing())
  const scope = effectScope()
  let timer = 0
  let pending: ReturnType<typeof api.call> | null = null
  let problemsOf = ''

  const problems = (path: string, diagrams: Diagram[]) => {
    if (problemsOf && problemsOf !== path) api.ui.setProblems(`plantuml:${problemsOf}`, [])
    problemsOf = path
    if (!path) return
    const list = diagrams.filter((d) => d.error).map((d) => ({ file: path, line: d.line + 1, col: 1, severity: 'error' as const, message: d.error!, source: 'PlantUML' }))
    api.ui.setProblems(`plantuml:${path}`, list)
  }

  async function render(t: Tab) {
    pending?.cancel()
    const call = api.call<Diagram[]>('render', { text: api.session.textOf(t.id), path: t.path, name: t.name, share })
    pending = call
    drawing.busy = true
    try {
      const diagrams = await call
      if (pending !== call) return
      Object.assign(drawing, { path: t.path, name: t.name, diagrams, failure: '' })
      problems(t.path, diagrams)
    } catch (err) {
      if (pending === call) Object.assign(drawing, { path: t.path, name: t.name, failure: api.ui.failureOf(err).message })
    } finally {
      if (pending === call) drawing.busy = false
    }
  }

  scope.run(() =>
    watch(
      () => {
        const t = tab()
        return t ? ([t.id, t.version] as const) : null
      },
      (now, old) => {
        window.clearTimeout(timer)
        const t = tab()
        if (!now || !t) {
          pending?.cancel()
          return
        }
        if (!old || old[0] !== now[0]) {
          if (old) Object.assign(drawing, emptyDrawing())
          void render(t)
        } else timer = window.setTimeout(() => render(t), 500)
      },
      { immediate: true },
    ),
  )

  return {
    drawing,
    stop: () => {
      scope.stop()
      window.clearTimeout(timer)
      pending?.cancel()
      problems('', [])
    },
  }
}
