import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig(({ mode }) => ({
  plugins: [vue(), tailwindcss()],
  // `vite build --mode desktop` (used by the Wails build) compiles the bridge
  // in and the browser mock out; every other mode keeps the mock.
  define: { __DESKTOP__: JSON.stringify(mode === 'desktop') },
  build: {
    rollupOptions: {
      output: {
        // The desktop shell loads these from disk; keeping the framework, the
        // icon set and the schema validator in their own chunks keeps the app
        // chunk small and lets the WebView parse them in parallel.
        manualChunks: {
          framework: ['vue', 'pinia', 'vue-i18n'],
          icons: ['lucide-vue-next'],
          schema: ['zod'],
        },
      },
    },
  },
}))