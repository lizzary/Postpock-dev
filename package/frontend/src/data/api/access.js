import { emit, events, store } from './events.js';
import { request } from './http.js';
import { databases, eachDatabase, readDatabases, within } from './databases.js';
import { SNAPSHOT_TROUBLES, snapshotTrouble } from '../domain/snapshots.js';

// Before authentication only /access is public. Keep the first-paint theme while
// waiting for the database's own preferences, without persisting any credentials.
const initial = {
  theme: globalThis.document?.documentElement.dataset.theme === 'dark' ? 'dark' : 'light',
  language: globalThis.navigator?.language?.startsWith('en') ? 'en' : 'zh-CN',
};
const preferences = store(initial);
let info, saved = initial, pending = [], writes = Promise.resolve(), epoch = 0;
let served;                       // the version of PostPock this page came from

function status(data) {
  const port = info?.port;
  const host = data.local ? '127.0.0.1' : globalThis.location?.hostname;
  return {
    locked: data.loginRequired, firstRun: data.firstRun, local: data.local,
    databaseProblem: databases.getSnapshot().problem,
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
    version: info.version, defaultDbPath: `${dir}\\data`, defaultModelFolder: `${dir}\\model`,
  }, saved, ...pending));
}

async function enter(data, at) {
  if (at !== epoch) return false;
  if (data.loginRequired) {
    reset();
  } else if (!info) {
    const [host, { problem }] = await Promise.all([request('/info'), readDatabases()]);
    if (at !== epoch) return false;
    // PostPock was updated while the page was open. Everything starts anew here, so it can do so with the page of the new version.
    if (served && served !== host.version && globalThis.location?.reload) {
      location.reload();
      return new Promise(() => {});
    }
    served = host.version;
    const prefs = problem ? saved : await request('/settings');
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

// Apply edits immediately, but send them in order. Queued edits must never
// cross a reset into a different database.
function update(patch) {
  const at = epoch;
  if (!info) return Promise.resolve({ ok: false });
  pending.push(patch);
  showPreferences();
  writes = writes.then(async () => {
    if (at !== epoch) return { ok: false };
    try {
      const result = await request('/settings', { method: 'PATCH', body: patch });
      if (at === epoch) saved = result;
      return { ok: true };
    } catch {
      return { ok: false };
    } finally {
      if (at === epoch) {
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
  /** Resolves once every edit so far has been saved. They are meant for the database that is the primary one now. */
  settled: () => writes,
  /** → { snapshots, pending: { total }, troubles: [{ databaseId, … }], see snapshotTrouble: the databases whose snapshots cannot be read, and are not counted } */
  async backup() {
    // Each database has a history of its own, and changes of its own that are not saved yet. One that cannot be read says nothing about the others.
    const troubles = [], parts = (await Promise.all(eachDatabase().map((id) => request(within('/snapshots', id), { quiet: SNAPSHOT_TROUBLES }).catch((error) => {
      const trouble = snapshotTrouble(error);
      if (!trouble) throw error;
      troubles.push({ databaseId: id, ...trouble });
    })))).filter(Boolean);
    const snapshots = parts.flatMap((part) => part.snapshots).sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
    return {
      snapshots: snapshots.map(({ id, createdAt, changes }) => ({ id, createdAt, changes: { total: total(changes) } })),
      pending: { total: parts.reduce((sum, part) => sum + total(part.working), 0) }, troubles,
    };
  },
};

export const folders = {
  async roots() {
    const { drives, folders } = await request('/host/places');
    return { drives, places: folders.map(({ name, path }) => ({ id: name, path })) };
  },
  /** accept: the extensions of files to list as well · models: count the index models that each folder has ready for use */
  async list(path, { accept = [], models } = {}) {
    const query = new URLSearchParams({ path, ...(models && { models }) });
    for (const ext of accept) query.append('ext', ext);
    try {
      const data = await request(`/host/folders?${query}`, { quiet: ['notFound'] });
      return {
        ok: true, path: data.path, parent: data.parent, database: data.database, models: data.models, files: data.files,
        entries: data.folders.map((f) => ({ name: f.name, path: f.path, database: f.database, models: f.models })),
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
