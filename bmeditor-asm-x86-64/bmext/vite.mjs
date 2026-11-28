const shared = {
  '@codemirror/state': 'bmeditor.shared.cmState',
  '@codemirror/language': 'bmeditor.shared.cmLanguage',
}

export function bmext({ name, entry = 'frontend/index.ts', outDir = 'dist/frontend' }) {
  return {
    define: { 'process.env.NODE_ENV': '"production"' },
    build: {
      outDir,
      emptyOutDir: true,
      lib: { entry, formats: ['iife'], name: 'bmext_' + name, fileName: () => 'index.js' },
      rollupOptions: {
        external: Object.keys(shared),
        output: { globals: shared, exports: 'named' },
      },
    },
  }
}
