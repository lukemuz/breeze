import { readFileSync } from 'node:fs';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'breeze-shell',
      apply: 'build',
      enforce: 'post',
      generateBundle(_, bundle) {
        const assets = Object.keys(bundle)
          .filter((name) => name.startsWith('assets/') && /(\.(js|css)|-latin-(opsz|wght)-normal-[^/]*\.woff2)$/.test(name))
          .map((name) => '/' + name);
        const source = 'const assets = ' + JSON.stringify(assets) + ';\n' + readFileSync('sw.js', 'utf8');
        this.emitFile({ type: 'asset', fileName: 'sw.js', source });
      },
    },
  ],
  clearScreen: false,
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8787',
        changeOrigin: true,
        ws: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: { output: { manualChunks: { markdown: ['react-markdown', 'remark-gfm'] } } },
  },
});
