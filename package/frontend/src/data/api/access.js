import { emit, events, store } from './events.js';
import { request } from './http.js';

// Before authentication only /access is public. Keep the first-paint theme while
// waiting for the library's own preferences, without persisting any credentials.
const initial = {
  theme: globalThis.document?.documentElement.dataset.theme === 'dark' ? 'dark' : 'light',
  language: globalThis.navigator?.language?.startsWith('en') ? 'en' : 'zh-CN',
};
const preferences = store(initial);
let info, saved = initial, pending = [], writes = Promise.resolve(), epoch = 0;
export const getDatabaseGeneration = () => info?.databaseGeneration;

function status(data) {
  const port = info?.port;
  const host = data.local ? '127.0.0.1' : globalThis.location?.hostname;
  return {
    locked: data.loginRequired, firstRun: data.firstRun, local: data.local,
    databaseProblem: info?.databaseProblem ?? null,
    password: { enabled: data.passwordEnabled, changedAt: data.passwordChangedAt, minLength: 4, maxLength: 128 },
    server: {
      enabled: data.serverEnabled, running: data.serverActive, port,
      addresses: data.addresses.map((a) => ({ ...a, id: a.url, kind: a.wireless ? 'wifi' : 'ethernet' })),
    },
    mcp: { enabled: data.mcpEnabled, endpoint: port ? `http://${host}:${port}/mcp` : '' },
  };
}
const session = store({ locked: true });

function reset() {
  epoch++;
  pending = [];
  writes = Promise.resolve();
  info = undefined;
  const { theme, language } = saved;
  saved = { theme, language };
  preferences.set(saved);
}

function showPreferences() {
  const dir = info.programDir.replace(/\\$/, '');
  preferences.set(Object.assign({
    version: info.version, dbPath: info.databaseDir,
    defaultDbPath: `${dir}\\data`, backupDir: `${dir}\\backup`,
  }, saved, ...pending));
}

async function enter(data, at) {
  if (at !== epoch) return false;
  if (data.loginRequired) {
    reset();
  } else if (!info) {
    const host = await request('/info');
    if (at !== epoch) return false;
    const prefs = host.databaseProblem ? saved : await request('/settings');
    if (at !== epoch) return false;
    info = host;
    saved = prefs;
    showPreferences();
  }
  session.set(status(data));
  return true;
}

export async function initializeAccess() {
  const at = epoch;
  await enter(await request('/access'), at);
}

// An event stream retains the cookie from when it was opened. Enabling a password
// revokes that stream even on the tab that just received the replacement cookie.
let changingCredentials;
async function verifySession() {
  await changingCredentials;
  await initializeAccess();
}
events.subscribe((topic, data) => {
  if (topic === 'reset') reset();
  if (topic === 'unauthorized') {
    reset();
    session.set({ locked: true });
  }
  if (topic === 'access' && info) {
    if (data.loginRequired) {
      const at = epoch;
      verifySession().catch(() => { if (at === epoch) emit('unauthorized'); });
    }
    else session.set(status(data));
  }
  if (topic === 'settings' && info) {
    saved = data;
    showPreferences();
  }
});
globalThis.document?.addEventListener('visibilitychange', () => {
  if (!document.hidden && session.getSnapshot().locked) verifySession().catch(() => {});
});

async function change(path, method, body, quiet = false) {
  const at = epoch;
  try {
    const data = await request(path, { method, body, quiet });
    return { ok: await enter(data, at) };
  } catch (err) {
    if (err.code === 'unauthorized' && method === 'DELETE') emit('unauthorized');
    if (err.code === 'unauthorized' && path === '/access/password') {
      // The current password may be wrong even though the session is still valid.
      await initializeAccess().catch(() => { if (at === epoch) emit('unauthorized'); });
    }
    return { ok: false, error: err.code === 'unauthorized' ? 'wrong' : err.code, retryIn: err.details?.retryAfter };
  }
}
function credentials(...args) {
  changingCredentials = change(...args);
  return changingCredentials;
}
const password = ({ current, next }) => credentials('/access/password', 'PUT', { password: next, currentPassword: current || undefined }, ['unauthorized']);

export const access = {
  ...session,
  login: (password) => credentials('/session', 'POST', { password }, ['unauthorized', 'rateLimited']),
  lock: () => credentials('/session', 'DELETE'),
  setPassword: password,
  disablePassword: (current) => password({ current, next: '' }),
  setServer: (enabled) => change('/access/server', 'PUT', { enabled }),
  setMcp: (enabled) => change('/access/mcp', 'PUT', { enabled }),
  completeSetup: ({ password, server, mcp }) => credentials('/setup', 'POST', {
    password: password || undefined, serverEnabled: server, mcpEnabled: mcp,
  }),
};

// Apply edits immediately, but send them in order. In particular, a switch must
// wait for a new library's inherited preferences, and queued edits must never
// cross a reset into a different database.
function update(patch) {
  const at = epoch;
  if (!info) return Promise.resolve({ ok: false });
  if (!patch.dbPath) {
    pending.push(patch);
    showPreferences();
  }
  writes = writes.then(async () => {
    if (at !== epoch) return { ok: false };
    try {
      if (patch.dbPath) {
        const next = await request('/database', { method: 'PUT', body: { path: patch.dbPath } });
        if (at === epoch) emit('databaseChanged', next);
      } else {
        const result = await request('/settings', { method: 'PATCH', body: patch });
        if (at === epoch) saved = result;
      }
      return { ok: true };
    } catch {
      return { ok: false };
    } finally {
      if (at === epoch && !patch.dbPath) {
        pending.shift();
        showPreferences();
      }
    }
  });
  return writes;
}

const total = ({ added, modified, deleted }) => added + modified + deleted;
export const settings = {
  ...preferences, update,
  async storage() {
    const name = info.databaseDir.slice(0, 2);
    const { space: { total, ...storage }, freeBytes, averageDailyBytes } = await request('/stats/overview');
    return { storage, disk: { name, free: freeBytes }, growth: averageDailyBytes };
  },
  async backup() {
    const { snapshots, working } = await request('/snapshots');
    return {
      snapshots: snapshots.reverse().map(({ id, createdAt, changes }) => ({ id, createdAt, changes: { total: total(changes) } })),
      pending: { total: total(working) },
    };
  },
};

export const folders = {
  async roots() {
    const { drives, folders } = await request('/host/places');
    return { drives, places: folders.map(({ name, path }) => ({ id: name, path })) };
  },
  async list(path, { accept = [] } = {}) {
    const query = new URLSearchParams({ path });
    for (const ext of accept) query.append('ext', ext);
    try {
      const data = await request(`/host/folders?${query}`, { quiet: ['notFound'] });
      return {
        ok: true, path: data.path, parent: data.parent, library: data.database, files: data.files,
        entries: data.folders.map((f) => ({ name: f.name, path: f.path, library: f.database })),
      };
    } catch {
      return { ok: false };
    }
  },
  async create(parent, name) {
    try {
      const entry = await request('/host/folders', { method: 'POST', body: { parent, name } });
      return { ok: true, path: entry.path };
    } catch {
      return { ok: false };
    }
  },
};
