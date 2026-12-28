import assert from 'node:assert/strict';
import { test } from 'node:test';
import { withBackend } from '../test-support/backend.js';

const http = globalThis.fetch;
test('development proxy forwards same-origin writes and event streams to the selected Go port', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ base }) => {
  const { createServer } = await import('vite');
  process.env.POSTPOCK_PORT = new URL(base).port;
  const vite = await createServer({
    server: { host: '127.0.0.1', port: 0, watch: null, open: false },
    optimizeDeps: { noDiscovery: true }, logLevel: 'error',
  });
  try {
    await vite.listen();
    const origin = 'http://127.0.0.1:' + vite.httpServer.address().port;
    const start = await http(origin + '/api/access');
    assert.equal((await start.json()).firstRun, true);
    const setup = (site) => http(origin + '/api/setup', {
      method: 'POST', headers: { Origin: site, 'Content-Type': 'application/json' }, body: '{}',
    });
    assert.equal((await setup('http://example.invalid')).status, 403);
    const accepted = await setup(origin);
    assert.equal((await accepted.json()).firstRun, false);
    const stream = await http(origin + '/api/events', { signal: AbortSignal.timeout(5000) });
    const reader = stream.body.getReader();
    const { value } = await reader.read();
    await reader.cancel();
    assert.match(new TextDecoder().decode(value), /event: access/);
  } finally {
    await vite.close();
  }
}));
