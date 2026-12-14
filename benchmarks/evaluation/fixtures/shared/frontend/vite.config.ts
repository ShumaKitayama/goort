import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const backendTarget = process.env.GOORT_BACKEND_URL ?? 'http://127.0.0.1:8080';
const vitePort = Number(process.env.VITE_PORT ?? 5173);

export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: vitePort,
    strictPort: true,
    proxy: {
      '/tenants': {
        target: backendTarget,
        changeOrigin: false,
      },
    },
  },
});
