import { bmext } from './bmext/vite.mjs'
import vue from '@vitejs/plugin-vue'

export default { plugins: [vue()], ...bmext({ name: 'bmeditor_asm_x86_64' }) }
