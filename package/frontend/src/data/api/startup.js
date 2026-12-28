import { access, settings, initializeAccess, getDatabaseGeneration } from './access.js';
import { readTasks } from './tasks.js';
import { readConnections } from './connections.js';
import { readFavorites } from './favorites.js';
import { readIndexSettings } from './indexSettings.js';
import { request } from './http.js';
import { connectEvents, emit, events, store } from './events.js';

export const startup = store({ ready: false });
let stop, starting = false, generation = 0, locked = true;

async function probe() {
  const status = await request('/access', { quiet: true });
  emit('access', status);
  if (status.loginRequired) return false;
  const info = await request('/info', { quiet: true });
  if (info.databaseDir !== settings.getSnapshot().dbPath || info.databaseGeneration !== getDatabaseGeneration() || info.databaseProblem !== access.getSnapshot().databaseProblem) {
    emit('reset');
    return false;
  }
  emit('refresh');
  return true;
}

async function load() {
  if (access.getSnapshot().databaseProblem) return;
  await Promise.all([readConnections(), readTasks(), readFavorites(), readIndexSettings()]);
}

export async function initialize() {
  const at = ++generation;
  stop?.();
  stop = null;
  starting = true;
  startup.set({ ready: false });
  try {
    await initializeAccess();
    if (at !== generation) return;
    locked = access.getSnapshot().locked;
    if (!locked) await load();
    if (at !== generation) return;
    if (!locked) stop = connectEvents(probe);
    startup.set({ ready: true });
  } catch (error) {
    if (at === generation) {
      locked = access.getSnapshot().locked;
      startup.set(locked && error.status === 401 ? { ready: true } : { error });
    }
  } finally {
    if (at === generation) starting = false;
  }
}

// Preserve the existing login-to-library transition. Preparing the first page
// waits for the shared stores even when another tab supplied the new cookie.
let preparation = Promise.resolve();
export const prepareSession = () => preparation;
access.subscribe(() => {
  const next = access.getSnapshot().locked;
  if (starting || locked === next) return;
  locked = next;
  stop?.();
  stop = null;
  if (locked) {
    emit('reset', { lock: true });
    return;
  }
  const at = generation;
  preparation = load().then(() => {
    if (at === generation && !locked) { stop?.(); stop = connectEvents(probe); }
  }, (error) => {
    if (at === generation) startup.set({ error });
  });
});

events.subscribe((topic, data) => {
  if (topic === 'databaseChanged') emit('reset');
  if (topic !== 'reset') return;
  generation++;
  preparation = Promise.resolve();
  if (!data?.lock) initialize();
});
