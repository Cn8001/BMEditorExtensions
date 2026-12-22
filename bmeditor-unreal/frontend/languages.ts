import { LanguageSupport, StreamLanguage } from '@codemirror/language'
import { json } from '@codemirror/legacy-modes/mode/javascript'

// .uproject and .uplugin are JSON, which is no grammar a manifest can name.
const support = new LanguageSupport(StreamLanguage.define(json))

export const languages = ['uproject', 'uplugin'].map((id) => ({ id, support: () => support }))
