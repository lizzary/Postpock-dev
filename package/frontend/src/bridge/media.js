// Media files by their id. The wall of the multimedia page, the lightbox and its film strip all show parts of the same
// long lists: what one of them has read is there for the others.
import { useCallback, useEffect, useSyncExternalStore } from 'react';
import { events } from '../data/api/events.js';
import { media } from '../data/api/media.js';

const ROOM = 4000;                 // files that are kept for later

const shelf = new Map();           // id → the file, or null when it is no longer there
const old = new Set();             // ids of files that were read before the library changed: good to show until they are read again
const waiting = new Map();         // id → the request it is part of
const writing = new Map();         // latest draft and pending replacement for each file
const users = new Set();           // lists of ids that are on show
const subs = new Set();
let version = 0, changes = 0, generation = 0;

function publish() {
  version++;
  for (const fn of subs) fn();
}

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
  if (changed) publish();
}
const inUse = () => new Set([...users].flat());
const drop = (id) => { shelf.delete(id); old.delete(id); };
/** Drop what was read first and is not on show, to have room for n more. */
function makeRoom(n) {
  let over = shelf.size + n - ROOM;
  if (over <= 0) return;
  const keep = inUse();
  for (const id of shelf.keys()) if (over > 0 && !keep.has(id) && !writing.has(id)) { drop(id); over--; }
}

function read(ids) {
  const at = changes;
  const request = media.items(ids).then((files) => {
    const current = ids.filter((id) => waiting.get(id) === request);
    put(current, files);
    for (const id of current) if (at === changes) old.delete(id); else old.add(id);     // the library changed meanwhile
  }).finally(() => { for (const id of ids) if (waiting.get(id) === request) waiting.delete(id); });
  for (const id of ids) waiting.set(id, request);
  return request;
}
let renewing = false;
/** Read again what is on show and old, one reading at a time. */
async function renew() {
  if (renewing) return;
  renewing = true;
  const next = () => [...inUse()].filter((id) => old.has(id) && !waiting.has(id) && !writing.has(id));
  try { for (let ids = next(); ids.length; ids = next()) await read(ids); } catch { /* what is there stays */ }
  renewing = false;
}

/** Have files at hand; resolves once all of them are. */
export function loadMedia(ids) {
  const wanted = ids.filter((id) => (!shelf.has(id) || old.has(id)) && !waiting.has(id) && !writing.has(id));
  if (wanted.length) { makeRoom(wanted.length); read(wanted).then(renew, () => { /* whoever waits for them is told */ }); }
  return Promise.all(new Set(ids.filter((id) => !shelf.has(id)).map((id) => waiting.get(id))));
}

events.subscribe((topic, data) => {
  if (topic === 'reset') {
    generation++;
    shelf.clear();
    old.clear();
    waiting.clear();
    writing.clear();
    users.clear();
    version++;
    return;
  }
  if (!['library', 'indexStatus', 'refresh', 'models'].includes(topic)) return;
  changes++;
  const keep = topic === 'refresh' && inUse();
  const posts = data?.postIds?.length && new Set(data.postIds);
  for (const [id, file] of shelf) {
    if (posts && file && !posts.has(file.post.id)) continue;
    if (keep && !keep.has(id) && !writing.has(id)) drop(id); else old.add(id);
  }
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
  return useCallback((id) => writing.get(id)?.draft ?? shelf.get(id), [seen]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** Saves the notes of a file; everything that shows it has them by the time this resolves. → the file, or null if it is gone */
export async function saveNotes(id, notes) {
  const before = shelf.get(id);
  if (!before) return null;
  // A PUT replaces every note. Expose the latest edit immediately so a quick
  // second edit builds on it, and commit in order even on a slow connection.
  const at = generation, previous = writing.get(id);
  const save = async () => {
    if (previous) await previous.done.catch(() => {});
    if (at !== generation) return null;
    const file = await media.saveNotes(id, notes);
    if (at !== generation) return null;
    put([id], file ? [file] : []);
    return file;
  };
  waiting.delete(id);
  const current = { draft: { ...before, notes }, done: save() };
  writing.set(id, current);
  publish();
  try { return await current.done; }
  finally {
    if (writing.get(id) === current) {
      writing.delete(id);
      publish();
      renew();
    }
  }
}
