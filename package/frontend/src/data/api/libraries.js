// The libraries that are open together. Settings, page layouts and MCP keys are those of the primary one, and nothing
// works without it. Everything else belongs to the library its author is in.
import { emit, events, store } from './events.js';
import { request } from './http.js';
import { libraryNames, librarySlots } from '../domain/libraries.js';

const NONE = { list: [], primary: null, several: false, problem: null, generation: null };
const state = store(NONE);

function view({ databases, generation }) {
  const names = libraryNames(databases.map((d) => d.path)), slots = librarySlots(databases.map((d) => d.id || d.path));
  const list = databases.map(({ id, path, primary, available, problem, freeBytes }, i) => ({
    id, path, primary, available, name: names[i], slot: slots.get(id || path),
    problem: available ? null : problem ?? 'unavailable', free: freeBytes ?? null,
  }));
  const primary = list[0] ?? null;
  return { list, primary, several: list.length > 1, problem: primary?.problem ?? null, generation };
}
const contents = ({ list }) => list.map((l) => l.id + (l.primary ? '*' : '') + (l.available ? '+' : '-')).sort().join();
/** Is the page still about the same libraries? Then what it shows holds, apart from what came or went with one of them. */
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
export async function readLibraries() {
  accept(await read());
  return state.getSnapshot();
}

/**
 * After the event stream was away: does what is known still hold? Not if there is another primary library, and not if
 * something was replaced while the libraries stayed the same, as when a snapshot was loaded.
 */
export async function compareLibraries() {
  const before = state.getSnapshot(), next = view(await read());
  const holds = contents(before) === contents(next) ? before.generation === next.generation : goesOn(before, next);
  if (holds) state.set(next);
  return holds;
}

let looking = false;
events.subscribe((topic, data) => {
  if (topic === 'reset') state.set(NONE);
  if (topic === 'databases') accept(data);
  // A request found its library gone. The service would tell in a few seconds.
  if (topic === 'libraryGone' && !looking) {
    looking = true;
    readLibraries().catch(() => {}).finally(() => { looking = false; });
  }
});

/** With several libraries open, says which of them a request is about. With only one there is nothing to say. */
export function within(path, id) {
  if (!id || !state.getSnapshot().several) return path;
  return path + (path.includes('?') ? '&' : '?') + 'databaseId=' + encodeURIComponent(id);
}
/** Those that can be used right now, or [undefined] for the only one: to ask each of them on its own. */
export function eachLibrary() {
  const { list, several } = state.getSnapshot();
  return several ? list.filter((l) => l.available).map((l) => l.id) : [undefined];
}

// Why a folder cannot be used is said where it was chosen, so nothing is announced here. → { ok, error }
async function change(path, method, body) {
  try {
    const data = await request('/database' + path, { method, body, quiet: true });
    if (data.databases) accept(data); else await readLibraries();
    return { ok: true };
  } catch (error) { return { ok: false, error }; }
}
export const libraries = {
  ...state,
  /** Another library becomes the primary one, together with those that were attached to it the last time. */
  open: (path) => change('', 'PUT', { path }),
  /** create: there is no library in this folder yet, start one */
  mount: (path, { create = false } = {}) => change('/mount', 'POST', { path, create }),
  unmount: (id) => change('/mount/' + encodeURIComponent(id), 'DELETE'),
  promote: (id) => change('/primary', 'PUT', { id }),
  /** Copies the settings of the primary library into others. */
  copySettings: (ids) => change('/sync', 'POST', { ids }),
};
