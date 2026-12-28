// Stand-ins for the backend's storage: config.toml (app settings) and the per-database settings tables.
// Browser storage keeps the mock's settings across reloads; any failure just means starting fresh.

const CONFIG_KEY = 'postpock.mock.config';
const SESSION_KEY = 'postpock.mock.session';
const dbKey = (path) => `postpock.mock.db:${path}${asked('empty') ? '?empty' : ''}`;

function read(key, fallback) {
  try { const raw = localStorage.getItem(key); return raw ? { ...fallback, ...JSON.parse(raw) } : fallback; } catch { return fallback; }
}
function write(key, value) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* storage unavailable: keep in memory only */ }
}

export const DEFAULT_DB_PATH = 'D:\\PostPock\\data';

/**
 * config.toml. The mock keeps the password itself so it can check it; the Go service stores only a hash.
 * `?first-run` in the address shows the first-launch setup again; `?no-models` starts without any index model, and `?empty` with an
 * empty database (see openLibrary in mock/backend.js).
 */
export function loadConfig() {
  const sysDark = typeof matchMedia === 'function' && matchMedia('(prefers-color-scheme: dark)').matches;
  const cfg = read(CONFIG_KEY, {
    language: 'en', theme: sysDark ? 'dark' : 'light', dbPath: DEFAULT_DB_PATH, syncThreads: 4,
    setupDone: false,
    password: { enabled: false, secret: null, changedAt: null },
    server: { enabled: false },
    mcp: { enabled: false, keys: null },
    index: {
      models: { ready: ['qwen3-embedding-0.6b', 'bge-m3'], text: 'qwen3-embedding-0.6b', image: null },   // ready: on this computer; the others: in use
      gpu: { checks: 0, checkedAt: null, runtime: false, enabled: false, devices: [] },
      onSync: { enabled: false, text: true, image: true, files: true },
      onCreate: { enabled: true, text: true, image: true, files: true },
      auto: { enabled: true, rules: { count: { on: true, x: 10, remind: true, background: false }, age: { on: true, x: 168, remind: true, background: false } } },
      remindersOff: false,
    },
  });
  if (asked('first-run')) cfg.setupDone = false;
  if (asked('no-models')) cfg.index = { ...cfg.index, models: { ready: [], text: null, image: null } };
  return cfg;
}
/** Words in the address that put the mock in a certain state, e.g. `?first-run`. */
export const asked = (word) => typeof location !== 'undefined' && new URLSearchParams(location.search).has(word);
export const saveConfig = (cfg) => write(CONFIG_KEY, cfg);

/** Page settings, favorites (null until there were any, see mock/favorites.js), posts that are ignored, last export configurations, the last viewed post and the days of use (see mock/stats.js) of one database. */
export function loadDbPrefs(path) {
  return read(dbKey(path), { views: {}, multimedia: {}, favorites: null, ignored: {}, exports: {}, lastViewed: null, use: {} });
}
export const saveDbPrefs = (path, prefs) => write(dbKey(path), prefs);

/** A signed-in browser tab (the Go service uses a session cookie). */
export function hasSession() {
  try { return sessionStorage.getItem(SESSION_KEY) === '1'; } catch { return false; }
}
export function setSession(on) {
  try { if (on) sessionStorage.setItem(SESSION_KEY, '1'); else sessionStorage.removeItem(SESSION_KEY); } catch { /* per page load only */ }
}
