import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'tarmac-launch',
      apply: 'build',
      // Fetch only the entry stylesheets in parallel with the launch screen.
      // main.tsx enables them before mounting React. Lazy chunks are untouched.
      transformIndexHtml(html) {
        return html.replaceAll(
          '<link rel="stylesheet" crossorigin',
          '<link rel="stylesheet" crossorigin data-launch-style media="not all" fetchpriority="high"',
        );
      },
    },
  ],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    // Cache the runtime independently of dashboard releases.
    rollupOptions: { output: { manualChunks: { react: ['react', 'react-dom/client'] } } },
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:7700',
        changeOrigin: true,
      },
    },
  },
});
