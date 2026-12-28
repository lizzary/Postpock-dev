import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { copyFile, mkdtempDisposable, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

// A production page should only use the built app, bundled fonts, API and
// library media. Check every request, including the ones made by lazy panels.
export function watchPage(page, base, errors) {
  page.on('pageerror', (error) => errors.push(error.stack));
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin !== base || !/^\/(?:$|index\.html$|favicon\.svg$|(?:assets|fonts|api|media)\/)/.test(url.pathname)) {
      errors.push(url.href);
    }
  });
}

export async function withBackend(t, run) {
  const exe = process.env.POSTPOCK_TEST_EXE;
  await using temp = await mkdtempDisposable(join(tmpdir(), 'postpock-test-'));
  const program = join(temp.path, 'postpock.exe');
  await copyFile(exe, program);
  await writeFile(join(temp.path, 'config.toml'), '[server]\nport = 16482\nopen_browser = false\n');
  const server = spawn(program, ['--no_tui'], { cwd: temp.path, windowsHide: true, signal: t.signal });
  const closed = once(server, 'close');
  try {
    const ready = Promise.withResolvers();
    let output = '';
    server.stdout.on('data', (chunk) => {
      output += chunk;
      const match = output.match(/Listening.*(http:\/\/127\.0\.0\.1:\d+)/);
      if (match) ready.resolve(match[1]);
    });
    server.stderr.on('data', (chunk) => { output += chunk; });
    const base = await Promise.race([ready.promise, closed.then(() => null)]);
    assert.ok(base, output);

    // Node's fetch needs the origin and cookie handling provided by a browser.
    const http = globalThis.fetch;
    let cookie = '';
    t.mock.method(globalThis, 'fetch', async (url, options = {}) => {
      const headers = { ...options.headers, Origin: base, Cookie: cookie };
      const response = await http(base + url, { ...options, headers });
      const session = response.headers.get('set-cookie');
      if (session) cookie = session.split(';')[0];
      return response;
    });

    return await run({ base, dir: temp.path });
  } finally {
    if (server.exitCode === null) server.stdin.end('/quit\n');
    await closed;
  }
}
