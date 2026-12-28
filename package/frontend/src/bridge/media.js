// Media files by their id. The wall of the multimedia page, the lightbox and its film strip all show parts of the same
// long lists: what one of them has read is there for the others.
import { useCallback, useEffect, useSyncExternalStore } from 'react';
import { events, media } from '../data/api/index.js';

const ROOM = 4000;                 // files that are kept for later

const shelf = new Map();           // id → the file, or null when it is no longer there
const old = new Set();             // ids of files that were read before the library changed: good to show until they are read again
const waiting = new Map();         // id → the request it is part of
const users = new Set();           // lists of ids that are on show
const subs = new Set();
let version = 0, changes = 0;

function put(ids, files) {
  const found = new Map(files.map((f) => [f.id, f]));
  let changed = false;
  for (const id of ids) {
    const next = found.get(id) ?? null, now = shelf.get(id);
    // what says the same stays the same object, so that nothing is drawn again for it
    if (now !== undefined && JSON.stringify(now) === JSON.stringify(next)) continue;
    shelf.set(id, next);
    changed = true;
  }
  if (!changed) return;
  version++;
  for (const fn of subs) fn();
}
const inUse = () => new Set([...users].flat());
const drop = (id) => { shelf.delete(id); old.delete(id); };
/** Drop what was read first and is not on show, to have room for n more. */
function makeRoom(n) {
  let over = shelf.size + n - ROOM;
  if (over <= 0) return;
  const keep = inUse();
  for (const id of shelf.keys()) if (over > 0 && !keep.has(id)) { drop(id); over--; }
}

function read(ids) {
  const at = changes;
  const request = media.items(ids).then((files) => {
    if (waiting.get(ids[0]) !== request) return;
    put(ids, files);
    for (const id of ids) if (at === changes) old.delete(id); else old.add(id);     // the library changed meanwhile
  }).finally(() => { for (const id of ids) if (waiting.get(id) === request) waiting.delete(id); });
  for (const id of ids) waiting.set(id, request);
  return request;
}
let renewing = false;
/** Read again what is on show and old, one reading at a time. */
async function renew() {
  if (renewing) return;
  renewing = true;
  const next = () => [...inUse()].filter((id) => old.has(id) && !waiting.has(id));
  try { for (let ids = next(); ids.length; ids = next()) await read(ids); } catch { /* what is there stays */ }
  renewing = false;
}

/** Have files at hand; resolves once all of them are. */
export function loadMedia(ids) {
  const wanted = ids.filter((id) => (!shelf.has(id) || old.has(id)) && !waiting.has(id));
  if (wanted.length) { makeRoom(wanted.length); read(wanted).then(renew, () => { /* whoever waits for them is told */ }); }
  return Promise.all(new Set(ids.filter((id) => !shelf.has(id)).map((id) => waiting.get(id))));
}

events.subscribe((topic) => {
  if (topic === 'reset') {
    shelf.clear();
    old.clear();
    waiting.clear();
    users.clear();
    version++;
    return;
  }
  if (!['library', 'indexStatus', 'refresh'].includes(topic)) return;
  changes++;
  const keep = topic === 'refresh' && inUse();
  for (const id of shelf.keys()) if (keep && !keep.has(id)) drop(id); else old.add(id);
  renew();
});

/** ids: a list that stays the same object while it says the same. → (id) => the file, undefined until it is read, null if it is gone */
export function useMediaItems(ids) {
  const seen = useSyncExternalStore((fn) => { subs.add(fn); return () => subs.delete(fn); }, () => version);
  useEffect(() => {
    users.add(ids);
    loadMedia(ids).catch(() => { /* asked for again with the next list */ });
    return () => { users.delete(ids); };
  }, [ids]);
  return useCallback((id) => shelf.get(id), [seen]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** Saves the notes of a file; everything that shows it has them by the time this resolves. → the file, or null if it is gone */
export async function saveNotes(id, notes) {
  if (!shelf.has(id)) return null;
  const file = await media.saveNotes(id, notes);
  put([id], file ? [file] : []);
  return file;
}
