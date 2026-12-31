import { emit, events } from './events.js';

// The same abort boundary covers reads, writes and uploads in one session/database.
let session = new AbortController();
events.subscribe((topic) => {
  if (topic !== 'reset') return;
  const previous = session;
  session = new AbortController();
  previous.abort();
});

export class ApiError extends Error {
  /** message: what the service says went wrong, in English. It is for whoever looks for the cause, and not shown */
  constructor(status, { code = 'internal', message, fields = [], data } = {}) {
    super(code);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.explanation = message;
    this.fields = fields;
    this.details = data;
  }
}

function failure(path, status, problem, quiet) {
  const error = new ApiError(status, problem);
  if ((error.code === 'databaseUnavailable' || error.code === 'libraryOffline') && !aboutDatabases(path)) emit('databaseGone');
  if (status === 401 && path !== '/session' && path !== '/access/password') emit('unauthorized', error);
  else if (quiet !== true && !(Array.isArray(quiet) && quiet.includes(error.code))) emit('error', error);
  return error;
}

// A chunk can end in the middle of a UTF-8 character, or contain several frames.
// Deliver complete lines before waiting for any more bytes from the server.
async function readLines(stream, signal, onFrame) {
  const reader = stream.getReader(), decoder = new TextDecoder();
  let pending = '';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      signal.throwIfAborted();
      const lines = (pending + decoder.decode(value, { stream: !done })).split('\n');
      pending = done ? '' : lines.pop();
      for (const line of lines) {
        signal.throwIfAborted();
        if (line.trim()) onFrame(JSON.parse(line));
      }
      if (done) return;
    }
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

// The SSE reset may arrive before the reply to the change that caused it.
const aboutDatabases = (path) => /^\/database(\/|$)/.test(path);

// Databases are opened and closed while pages are open. That takes a moment, and reading can wait for it. An edit must
// not: it was meant for the databases as they were.
const WAITS = [150, 300, 600, 1200, 2400, 4800];

/** reads: nothing is changed, although it is a POST */
export async function request(path, { method = 'GET', body, reads = method === 'GET', signal, quiet, onFrame, keepalive = false } = {}, waits = 0) {
  const cancel = aboutDatabases(path) ? signal : signal ? AbortSignal.any([session.signal, signal]) : session.signal;
  let response, text;
  try {
    response = await fetch('/api' + path, {
      method, signal: cancel, credentials: 'same-origin', keepalive,
      ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
    });
    if (response.ok && onFrame) return await readLines(response.body, cancel, onFrame);
    text = await response.text();
  } catch (error) {
    if (cancel?.aborted || error.name === 'AbortError') throw error;
    if (error instanceof SyntaxError) throw failure(path, response?.status, { code: 'badResponse' }, quiet);
    throw failure(path, 0, { code: 'network' }, quiet);
  }
  cancel?.throwIfAborted();
  let data;
  try {
    data = text && JSON.parse(text);
  } catch {
    throw failure(path, response.status, { code: 'badResponse' }, quiet);
  }
  if (reads && data?.code === 'switching' && waits < WAITS.length) {
    await new Promise((resolve) => { setTimeout(resolve, WAITS[waits]); });
    cancel?.throwIfAborted();
    return request(path, { method, body, reads, signal, quiet, onFrame }, waits + 1);
  }
  if (!response.ok) throw failure(path, response.status, data || undefined, quiet);
  return data === '' ? null : data;
}

// XHR exposes upload progress without buffering a multi-gigabyte file in JS.
export function upload(path, file, onProgress, signal) {
  const scope = session.signal;
  const cancel = signal ? AbortSignal.any([scope, signal]) : scope;
  return new Promise((resolve, reject) => {
    cancel.throwIfAborted();
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api' + path);
    xhr.responseType = 'json';
    const abort = () => xhr.abort();
    xhr.upload.onprogress = (e) => { if (e.lengthComputable && e.total) onProgress?.(e.loaded / e.total); };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300 && xhr.response) resolve(xhr.response);
      else reject(failure(path, xhr.status, xhr.response ?? { code: 'badResponse' }, ['badResponse', 'internal', 'network']));
    };
    xhr.onabort = () => reject(cancel.reason);
    // The editor supplies a retry action for a dropped connection.
    xhr.onerror = () => reject(new ApiError(0, { code: 'network' }));
    xhr.onloadend = () => cancel.removeEventListener('abort', abort);
    cancel.addEventListener('abort', abort, { once: true });
    xhr.send(file);
  });
}
