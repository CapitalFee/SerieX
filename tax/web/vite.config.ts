import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath, URL } from 'node:url';

export default defineConfig({
  plugins: [react()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    // 127.0.0.1, not "localhost" (which can mean the IPv6 address only), so http://127.0.0.1:5193 works
    host: '127.0.0.1',
    port: 5193,
    strictPort: true,
    proxy: { '/api': { target: process.env.SXT_API ?? 'http://127.0.0.1:8070', changeOrigin: false } },
  },
  build: { outDir: 'dist', sourcemap: false, chunkSizeWarningLimit: 2000 },
});
