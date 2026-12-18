import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import fs from 'node:fs';
import path from 'node:path';

const outDir = path.resolve(__dirname, '../internal/server/api/webdist');

function preserveGitkeep() {
  return {
    name: 'preserve-webdist-gitkeep',
    closeBundle() {
      fs.mkdirSync(outDir, { recursive: true });
      fs.writeFileSync(path.join(outDir, '.gitkeep'), '');
    },
  };
}

export default defineConfig({
  plugins: [react(), preserveGitkeep()],
  base: '/',
  build: {
    outDir,
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 900,
    rollupOptions: {
      output: {
        manualChunks: {
          carbon: ['@carbon/react', '@carbon/icons-react'],
          xterm: ['@xterm/xterm', '@xterm/addon-fit'],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8090',
        changeOrigin: true,
        ws: true,
      },
      '/legacy': {
        target: 'http://127.0.0.1:8090',
        changeOrigin: true,
      },
    },
  },
});
