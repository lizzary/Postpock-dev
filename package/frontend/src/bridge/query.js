// A small stale-while-revalidate cache between the UI and the data layer.
// Each query names the change topics it depends on; when the data layer announces a topic, live queries refetch.
import { use, useEffect, useReducer, useRef, useState } from 'react';
import { events } from '../data/api/index.js';

let generation = 0;
const cache = new Map();        // key → last data
const active = new Map();       // key → Set(refetch)
const ahead = new Map();        // key → what was asked for before anybody needed it, while it is on its way

// Filters, searches and calendar days generate distinct keys. Keep recent
// results for back navigation without retaining every result of a long visit.
function remember(key, data) {
  cache.delete(key);
  cache.set(key, data);
  if (cache.size > 64) cache.delete(cache.keys().next().value);
}

events.subscribe((topic) => {
  if (topic === 'reset') {
    generation++;
    cache.clear();
    ahead.clear();
    active.clear();
    suspended.clear();
    return;
  }
  for (const [key, set] of active) {
    const topics = key.split('|')[0].split(',');
    if (topic === 'refresh' || topics.includes(topic)) for (const fn of set) fn();
  }
});

/**
 * useQuery(key, fetcher, topics) → { data, settled, loading, error, refetch }
 * The previous data stays visible while a new key loads (no flashes between pages); settled: it is that of this key.
 * Pass key = null to skip.
 */
export function useQuery(key, fetcher, topics = [], { retain = true } = {}) {
  const full = key == null ? null : `${topics.join(',')}|${key}`;
  const [state, setState] = useState(() => ({ data: full ? cache.get(full) : undefined, of: cache.has(full) ? full : null, loading: full != null, error: null }));
  const fetchRef = useRef(fetcher);
  fetchRef.current = fetcher;

  useEffect(() => {
    if (full == null) { setState({ data: undefined, of: null, loading: false, error: null }); return undefined; }
    const started = generation;
    let alive = true, busy = false, changed = false;
    const ask = (request) => {
      busy = true;
      changed = false;
      setState((s) => ({ ...(cache.has(full) ? { data: cache.get(full), of: full } : { data: s.data, of: s.of }), loading: true, error: null }));
      const settle = (done) => { if (!alive || started !== generation) return; busy = false; done(); if (changed) run(); };
      request.then(
        (data) => settle(() => { if (retain) remember(full, data); setState({ data, of: full, loading: false, error: null }); }),
        (error) => settle(() => setState((s) => ({ ...s, loading: false, error }))),
      );
    };
    // one at a time: what changes while the answer is on its way is asked for after it, however often it does
    const run = () => { if (busy) changed = true; else ask(fetchRef.current()); };
    ask(ahead.get(full) ?? fetchRef.current());
    if (!active.has(full)) active.set(full, new Set());
    active.get(full).add(run);
    return () => { alive = false; active.get(full)?.delete(run); if (!active.get(full)?.size) active.delete(full); };
  }, [full, retain]);

  return { ...state, settled: full != null && state.of === full, refetch: () => { for (const fn of active.get(full) ?? []) fn(); } };
}

/**
 * Have a query's data in the cache before it is asked for; resolves once it is. What is there already is left alone, and
 * who asks while it is on its way gets the same answer.
 */
export async function preloadQuery(key, fetcher, topics = []) {
  const full = `${topics.join(',')}|${key}`;
  if (cache.has(full)) return;
  if (!ahead.has(full)) {
    const started = generation;
    const pending = fetcher().then((data) => {
      if (started === generation && !cache.has(full)) remember(full, data);
      return data;
    }).finally(() => { if (pending === ahead.get(full)) ahead.delete(full); });
    ahead.set(full, pending);
  }
  await ahead.get(full).catch(() => {});
}

// ------------------------------------------------------------------ suspense queries (page data)
// Pages read their data through Suspense, so a navigation inside startTransition keeps the current page on screen
// until the next one is ready — and the view transition can morph between two complete pages.
const suspended = new Map();      // key → { status, data, error, promise, fetcher, listeners, ahead }

events.subscribe((topic) => {
  for (const [key, e] of suspended) {
    const topics = key.split('|')[0].split(',');
    if (topic === 'refresh' || topics.includes(topic)) outdated(key, e);
  }
});

/** What was read for a page has changed since: a page that is shown gets it anew, and what is only kept is let go. */
function outdated(full, entry) {
  // Keep the initial promise stable across a Suspense retry.
  if (entry.status === 'pending') entry.changed = true;
  else if (entry.listeners.size || entry.ahead) refreshPage(full, entry);
  else letGo(full, entry);
}

// It is not kept up to date any more. A page that was drawn with it but does not listen yet has to read it again.
function letGo(full, entry) {
  entry.changed = true;
  suspended.delete(full);
}

// entry.refreshing: a promise while it is being read again
function refreshPage(full, entry) {
  if (entry.refreshing) { entry.changed = true; return; }
  const revision = entry.revision;
  entry.changed = false;
  entry.refreshing = entry.fetcher().then((data) => {
    if (entry.revision !== revision || suspended.get(full) !== entry) return;
    entry.data = data;
    for (const fn of entry.listeners) fn();
  }, () => {}).finally(() => {
    entry.refreshing = null;
    if (entry.changed && suspended.get(full) === entry) refreshPage(full, entry);
  });
}

function suspenseEntry(full, fetcher) {
  let e = suspended.get(full);
  if (!e) {
    e = { status: 'pending', generation, revision: 0, listeners: new Set(), fetcher };
    const p = fetcher();
    // React reads status/value on the thenable, so a settled promise never suspends again
    p.then((data) => {
      p.status = 'fulfilled';
      p.value = data;
      e.status = 'done';
      e.data = data;
      if (e.changed && suspended.get(full) === e) refreshPage(full, e);
    }, (error) => {
      p.status = 'rejected';
      p.reason = error;
      e.status = 'error';
    });
    e.promise = p;
    suspended.set(full, e);
    if (suspended.size > 32) {
      for (const [key, entry] of suspended) {
        if (entry.status !== 'done' || entry.listeners.size || entry.ahead) continue;
        letGo(key, entry);
        if (suspended.size <= 32) break;
      }
    }
  }
  e.fetcher = fetcher;
  return e;
}

// A rejected promise must stay in the cache until React commits its error boundary.
export function clearFailedPages() {
  for (const [key, entry] of suspended) if (entry.status === 'error') suspended.delete(key);
}

/** Ask for something that is going to be needed once what comes before it is there, so that one does not wait for the other. */
export const startSuspense = (key, fetcher, topics = []) => { suspenseEntry(`${topics.join(',')}|${key}`, fetcher); };

/**
 * Start a page's data early; resolves to it once it is in the cache (a later useSuspenseQuery then renders at once), or to
 * undefined if it could not be read. It is kept up to date until somebody uses it, or it is released.
 */
export function preloadSuspense(key, fetcher, topics = []) {
  const e = suspenseEntry(`${topics.join(',')}|${key}`, fetcher);
  e.ahead = true;
  return e.promise.then((data) => data, () => undefined);
}

/** What was read ahead is not needed after all, or could not be read and has to be asked for again. */
export function releaseSuspense(key, topics = []) {
  const full = `${topics.join(',')}|${key}`, e = suspended.get(full);
  if (e?.status === 'error') suspended.delete(full); else if (e) e.ahead = false;
}

/** Show `data` in place of what a page has now (the answer to a save), instead of the old data until the next refresh. */
export function replaceSuspense(key, topics, data) {
  const e = suspended.get(`${topics.join(',')}|${key}`);
  if (e?.status !== 'done') return;
  e.revision++;
  e.data = data;
  for (const fn of e.listeners) fn();
}

/** The data of a page is known to have changed, before the event that tells of it is here. Resolves once a page that shows it has the new data. */
export async function renewSuspense(key, topics) {
  const full = `${topics.join(',')}|${key}`, entry = suspended.get(full);
  if (!entry) return;
  const before = entry.refreshing;
  outdated(full, entry);
  await before;                    // that was asked for too early, and is followed by another one
  await entry.refreshing;
}

/** useSuspenseQuery(key, fetcher, topics) → data. Suspends until the first load; later refreshes are silent. */
export function useSuspenseQuery(key, fetcher, topics = []) {
  const full = `${topics.join(',')}|${key}`;
  const [, rerender] = useReducer((x) => x + 1, 0);
  const e = suspenseEntry(full, fetcher);
  useEffect(() => {
    if (e.generation !== generation) return;
    const entry = suspended.get(full) ?? e;
    if (!suspended.has(full)) suspended.set(full, entry);
    entry.listeners.add(rerender);
    entry.ahead = false;
    // it may have changed after it was drawn, while nobody was listening
    if (entry.changed) outdated(full, entry);
    return () => {
      entry.listeners.delete(rerender);
      // View changes do not emit library events. Reload their saved state on
      // return and avoid retaining the entire ID list for every media filter.
      if ((key === 'home' || key === 'favorites' || /^(multimedia|view):/.test(key)) && !entry.listeners.size && suspended.get(full) === entry) suspended.delete(full);
    };
  }, [full, e]);
  use(e.promise);
  return e.data;
}

/** The value as it was while a new one says the same, so that nothing is worked out again for data that was only read again. */
export function useSteady(value) {
  const kept = useRef({ input: value, result: value });
  if (kept.current.input !== value) {
    const { result } = kept.current;
    kept.current = { input: value, result: JSON.stringify(result) === JSON.stringify(value) ? result : value };
  }
  return kept.current.result;
}

/** Debounce a changing value (for search-as-you-type and live previews). */
export function useDebounced(value, ms) {
  const [v, setV] = useState(value);
  useEffect(() => { const t = setTimeout(() => setV(value), ms); return () => clearTimeout(t); }, [value, ms]);
  return v;
}
