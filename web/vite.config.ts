import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '');
  const devTarget = env.VITE_DEV_TARGET ?? 'http://192.168.8.221:8080';
  return {
    plugins: [react()],
    build: {
      outDir: '../internal/webui/dist',
      emptyOutDir: true,
      sourcemap: false,
    },
    server: {
      proxy: {
        '/api': devTarget,
        '/rpi_cam': devTarget,
      },
    },
  };
});
