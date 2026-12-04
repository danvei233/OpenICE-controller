import { fileURLToPath, URL } from 'node:url';
import tailwind from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

const api = 'http://127.0.0.1:18830';
export default defineConfig({
  plugins: [react(), tailwind()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    host: '127.0.0.1', port: 5174, strictPort: true,
    proxy: { '/api/v1': {
      target: api, changeOrigin: true,
      configure(proxy) {
        proxy.on('proxyReq', (outgoing, incoming) => {
          const host=incoming.headers.host ?? '';
          if (/^127\.0\.0\.1:\d+$/.test(host) && incoming.headers.origin === `http://${host}`) outgoing.setHeader('Origin',api);
        });
      },
    } },
  },
});
