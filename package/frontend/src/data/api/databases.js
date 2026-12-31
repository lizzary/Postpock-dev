// The databases that are open together. Settings, page layouts, platform accounts and MCP keys are those of the primary
// one, and nothing works without it. Everything else belongs to the database its author is in.
import { emit, events, store } from './events.js';
import { request } from './http.js';
import { databaseNames, databaseSlots } from '../domain/databases.js';

const NONE = { list: [], primary: null, several: false, problem: null, generation: null };
const state = store(NONE);

// problem: why it cannot be opened, or null. With 'databaseVersion' there is also version: { reason, found }. found: the version of PostPock it is from ·
// reason: 'newer' (than this PostPock), 'migration' (older, and it could not be converted), 'space' (there was no room for that) or 'unknown'
// needs: the version of PostPock it takes to open it, if that is all that is the matter
function view({ databases, generation }) {
  const names = databaseNames(databases.map((d) => d.path)), slots = databaseSlots(databases.map((d) => d.id || d.path));
  const list = databases.map(({ id, path, primary, available, problem, version, freeBytes }, i) => ({
    id, path, primary, available, name: names[i], slot: slots.get(id || path),
    problem: available ? null : problem ?? 'unavailable', version: version ?? null, needs: version?.reason === 'newer' ? version.found : null, free: freeBytes ?? null,
  }));
  const primary = list[0] ?? null;
  return { list, primary, several: list.length > 1, problem: primary?.problem ?? null, generation };
}
const contents = ({ list }) => list.map((l) => l.id + (l.primary ? '*' : '') + (l.available ? '+' : '-')).sort().join();
/** Is the page still about the same databases? Then what it shows holds, apart from what came or went with one of them. */
const goesOn = (before, next) => !before.problem && !next.problem && before.list.some((l) => l.id === next.primary?.id);

// The answer to a change and the event about it carry the same list, in either order.
function accept(data) {
  const before = state.getSnapshot(), next = view(data);
  if (before.generation != null && next.generation < before.generation) return;
  state.set(next);
  if (!before.list.length || contents(before) === contents(next)) return;
  emit(goesOn(before, next) ? 'refresh' : 'reset');
}

const read = () => request('/database', { quiet: true });
export async function readDatabases() {
  accept(await read());
  return state.getSnapshot();
}

/**
 * After the event stream was away: does what is known still hold? Not if there is another primary database, and not if
 * something was replaced while the databases stayed the same, as when a snapshot was loaded.
 */
export async function compareDatabases() {
  const before = state.getSnapshot(), next = view(await read());
  const holds = contents(before) === contents(next) ? before.generation === next.generation : goesOn(before, next);
  if (holds) state.set(next);
  return holds;
}

let looking = false;
events.subscribe((topic, data) => {
  if (topic === 'reset') state.set(NONE);
  if (topic === 'databases') accept(data);
  // A request found its database gone. The service would tell in a few seconds.
  if (topic === 'databaseGone' && !looking) {
    looking = true;
    readDatabases().catch(() => {}).finally(() => { looking = false; });
  }
});

/** With several databases open, says which of them a request is about. With only one there is nothing to say. */
export function within(path, id) {
  if (!id || !state.getSnapshot().several) return path;
  return path + (path.includes('?') ? '&' : '?') + 'databaseId=' + encodeURIComponent(id);
}
/** Those that can be used right now, or [undefined] for the only one: to ask each of them on its own. */
export function eachDatabase() {
  const { list, several } = state.getSnapshot();
  return several ? list.filter((l) => l.available).map((l) => l.id) : [undefined];
}

// Why a folder cannot be used is said where it was chosen, so nothing is announced here. → { ok, error }
async function change(path, method, body) {
  try {
    const data = await request('/database' + path, { method, body, quiet: true });
    if (data.databases) accept(data); else await readDatabases();
    return { ok: true };
  } catch (error) {
    // It is open already, which this page may not have heard yet, as after a restart.
    if (error.details?.reason === 'mounted') await readDatabases().catch(() => {});
    return { ok: false, error };
  }
}
export const databases = {
  ...state,
  /** Another database becomes the primary one, together with those that were attached to it the last time. */
  open: (path) => change('', 'PUT', { path }),
  /** create: there is no database in this folder yet, start one */
  mount: (path, { create = false } = {}) => change('/mount', 'POST', { path, create }),
  unmount: (id) => change('/mount/' + encodeURIComponent(id), 'DELETE'),
  promote: (id) => change('/primary', 'PUT', { id }),
  /** Copies the settings of the primary database into others. */
  copySettings: (ids) => change('/sync', 'POST', { ids }),
};
