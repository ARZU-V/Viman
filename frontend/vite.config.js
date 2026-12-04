import { defineConfig } from 'vite'
import tailwindcss from '@tailwindcss/vite'
import preact from '@preact/preset-vite'

export default defineConfig({
  plugins: [tailwindcss(), preact()],
    server: {
    proxy: {
      '/api': {
        // Override with VIMAN_API=http://host:port to point at another backend.
        target: process.env.VIMAN_API || 'http://127.0.0.1:3000',
        changeOrigin: true,
      },
    },
  },

})