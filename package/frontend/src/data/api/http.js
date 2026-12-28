import { emit, events } from './events.js';

// The same abort boundary covers reads, writes and uploads in one session/library.
let session = new AbortController();
events.subscribe((topic) => {
  if (topic !== 'reset') return;
  const previous = session;
  session = new AbortController();
  previous.abort();
});

export class ApiError extends Error {
  constructor(status, { code = 'internal', fields = [], data } = {}) {
    super(code);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.fields = fields;
    this.details = data;
  }
}

function failure(path, status, problem, quiet) {
  const error = new ApiError(status, problem);
  if (status === 401 && path !== '/session' && path !== '/access/password') emit('unauthorized', error);
  else if (quiet !== true && !(Array.isArray(quiet) && quiet.includes(error.code))) emit('error', error);
  return error;
}

export async function request(path, { method = 'GET', body, signal, quiet, ndjson } = {}) {
  // The SSE reset may arrive before the successful directory-switch reply.
  const cancel = path === '/database' ? signal : signal ? AbortSignal.any([session.signal, signal]) : session.signal;
  let response, text;
  try {
    response = await fetch('/api' + path, {
      method, signal: cancel, credentials: 'same-origin',
      ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
    });
    text = await response.text();
  } catch (error) {
    if (cancel?.aborted || error.name === 'AbortError') throw error;
    throw failure(path, 0, { code: 'network' }, quiet);
  }
  cancel?.throwIfAborted();
  let data;
  try {
    data = ndjson && response.ok ? text.split(/\r?\n/).filter(Boolean).map((line) => JSON.parse(line)) : text && JSON.parse(text);
  } catch {
    throw failure(path, response.status, { code: 'badResponse' }, quiet);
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
