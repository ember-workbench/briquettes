import { defineConfig } from 'vite';
import { extensions, classicEmberSupport, ember } from '@embroider/vite';
import { babel } from '@rollup/plugin-babel';
export default defineConfig({
  plugins: [classicEmberSupport(), ember(), babel({ babelHelpers: 'runtime', extensions })],
  ssr: {
    noExternal: true,
    external: ['simple-dom', '@simple-dom/serializer', '@simple-dom/void-map', 'isomorphic-dompurify'],
  },
  server: { proxy: { '/api': process.env.BRIQUETTES_API_ORIGIN ?? 'http://127.0.0.1:8000' } },
});
