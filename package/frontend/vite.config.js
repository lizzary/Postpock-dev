import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// The reference project lives next to the app; keep Vite's scanner and watcher out of it.
const IGNORED = ['**/The-Pelican-Test-reference-project/**', '**/.idea/**', '**/font/**'];

/**
 * What a pointer sees when it points at something, a finger sees while it presses it. Left as they are written, :hover
 * styles would stay on after a touch, so every such rule is put out twice: as it is for whatever can point, and with
 * :active in its place for a finger.
 */
const pressForHover = {
  postcssPlugin: 'press-for-hover',
  Once(root, { AtRule }) {
    root.walkRules(/:hover/, (rule) => {
      for (let up = rule.parent; up; up = up.parent) if (up.type === 'atrule' && /\bhover\b/.test(up.params)) return;       // it says itself what it is for
      const points = rule.selectors.filter((x) => x.includes(':hover')), others = rule.selectors.filter((x) => !x.includes(':hover'));
      const when = (params, selectors) => new AtRule({ name: 'media', params, nodes: [rule.clone({ selectors })] });
      rule.replaceWith([
        ...(others.length ? [rule.clone({ selectors: others })] : []),
        when('(hover: hover) and (pointer: fine)', points),
        when('(hover: none), (pointer: coarse)', points.map((x) => x.replaceAll(':hover', ':active'))),
      ]);
    });
  },
};

// During development keep cookies, uploads, EventSource and media same-origin.
// Go accepts writes only from its own Origin. Never rewrite foreign origins.
const backend = 'http://127.0.0.1:' + (process.env.POSTPOCK_PORT || '6180');
const proxy = Object.fromEntries(['/api', '/media'].map((prefix) => [prefix, {
  target: backend, changeOrigin: true,
  configure(server) {
    server.on('proxyReq', (out, req) => {
      if (req.headers.origin === 'http://' + req.headers.host) out.setHeader('Origin', backend);
    });
  },
}]));

export default defineConfig({
  plugins: [react()],
  base: './',
  css: { postcss: { plugins: [pressForHover] } },
  optimizeDeps: { entries: ['index.html'] },
  server: { port: 5190, proxy, watch: { ignored: IGNORED } },
  worker: { format: 'es' },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 900,
  },
});
