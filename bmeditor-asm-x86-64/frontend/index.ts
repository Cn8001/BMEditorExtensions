import type { ExtensionAPI } from '../bmext/bmeditor'
import { assembly } from './language'

export default function activate(api: ExtensionAPI) {
  api.register({ languages: [assembly] })
}
