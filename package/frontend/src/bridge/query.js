// A small stale-while-revalidate cache between the UI and the data layer.
// Each query names the change topics it depends on; when the data layer announces a topic, live queries refetch.
import { use, useEffect, useReducer, useRef, useState } from 'react';
import { events } from '../data/api/index.js';

const cache = new Map();        // key → last data
const active = new Map();       // key → Set(refetch)
const ahead = new Map();        // key → what was asked for before anybody needed it, while it is on its way

events.subscribe((topic) => {
  for (const [key, set] of active) {
    const topics = key.split('|')[0].split(',');
    // a language change relabels data, so settings refreshes every live query
    if (topic === 'settings' || topics.includes(topic)) for (const fn of set) fn();
  }
});

/**
 * useQuery(key, fetcher, topics) → { data, settled, loading, error, refetch }
 * The previous data stays visible while a new key loads (no flashes between pages); settled: it is that of this key.
 * Pass key = null to skip.
 */
export function useQuery(key, fetcher, topics = []) {
  const full = key == null ? null : `${topics.join(',')}|${key}`;
  const [state, setState] = useState(() => ({ data: full ? cache.get(full) : undefined, of: cache.has(full) ? full : null, loading: full != null, error: null }));
  const fetchRef = useRef(fetcher);
  fetchRef.current = fetcher;

  useEffect(() => {
    if (full == null) { setState({ data: undefined, of: null, loading: false, error: null }); return undefined; }
    let alive = true, busy = false, changed = false;
    const ask = (request) => {
      busy = true;
      changed = false;
      setState((s) => ({ ...(cache.has(full) ? { data: cache.get(full), of: full } : { data: s.data, of: s.of }), loading: true, error: null }));
      const settle = (done) => { if (!alive) return; busy = false; done(); if (changed) run(); };
      request.then(
        (data) => settle(() => { cache.set(full, data); setState({ data, of: full, loading: false, error: null }); }),
        (error) => settle(() => setState((s) => ({ ...s, loading: false, error }))),
      );
    };
    // one at a time: what changes while the answer is on its way is asked for after it, however often it does
    const run = () => { if (busy) changed = true; else ask(fetchRef.current()); };
    ask(ahead.get(full) ?? fetchRef.current());
    if (!active.has(full)) active.set(full, new Set());
    active.get(full).add(run);
    return () => { alive = false; active.get(full)?.delete(run); if (!active.get(full)?.size) active.delete(full); };
  }, [full]);

  return { ...state, settled: full != null && state.of === full, refetch: () => { for (const fn of active.get(full) ?? []) fn(); } };
}

/**
 * Have a query's data in the cache before it is asked for; resolves once it is. What is there already is left alone, and
 * who asks while it is on its way gets the same answer.
 */
export async function preloadQuery(key, fetcher, topics = []) {
  const full = `${topics.join(',')}|${key}`;
  if (cache.has(full)) return;
  if (!ahead.has(full)) ahead.set(full, fetcher().then((data) => { if (!cache.has(full)) cache.set(full, data); return data; }).finally(() => ahead.delete(full)));
  await ahead.get(full).catch(() => {});
}

// ------------------------------------------------------------------ suspense queries (page data)
// Pages read their data through Suspense, so a navigation inside startTransition keeps the current page on screen
// until the next one is ready — and the view transition can morph between two complete pages.
const suspended = new Map();      // key → { status, data, error, promise, fetcher, listeners, ahead }

events.subscribe((topic) => {
  for (const [key, e] of suspended) {
    const topics = key.split('|')[0].split(',');
    if (topic !== 'settings' && !topics.includes(topic)) continue;
    // what no page shows is read again when one does; what was loaded ahead for a page about to open is kept fresh
    if (!e.listeners.size && !e.ahead) { suspended.delete(key); continue; }
    e.fetcher().then((data) => { e.data = data; e.status = 'done'; for (const fn of e.listeners) fn(); }, () => {});
  }
});

function suspenseEntry(full, fetcher) {
  let e = suspended.get(full);
  if (!e) {
    e = { status: 'pending', listeners: new Set(), fetcher };
    const p = fetcher();
    // React reads status/value on the thenable, so a settled promise never suspends again
    p.then((d) => { p.status = 'fulfilled'; p.value = d; e.status = 'done'; e.data = d; },
      (err) => { p.status = 'rejected'; p.reason = err; e.status = 'error'; e.error = err; suspended.delete(full); });
    e.promise = p;
    suspended.set(full, e);
  }
  e.fetcher = fetcher;
  return e;
}

/** Start a page's data early; resolves once it is in the cache (a later useSuspenseQuery then renders at once). */
export function preloadSuspense(key, fetcher, topics = []) {
  const e = suspenseEntry(`${topics.join(',')}|${key}`, fetcher);
  e.ahead = true;
  return e.promise.then(() => undefined, () => undefined);
}

/** Show `data` in place of what a page has now (the answer to a save), instead of the old data until the next refresh. */
export function replaceSuspense(key, topics, data) {
  const e = suspended.get(`${topics.join(',')}|${key}`);
  if (e?.status !== 'done') return;
  e.data = data;
  for (const fn of e.listeners) fn();
}

/** useSuspenseQuery(key, fetcher, topics) → data. Suspends until the first load; later refreshes are silent. */
export function useSuspenseQuery(key, fetcher, topics = []) {
  const full = `${topics.join(',')}|${key}`;
  const [, rerender] = useReducer((x) => x + 1, 0);
  const e = suspenseEntry(full, fetcher);
  useEffect(() => {
    const entry = suspended.get(full) ?? e;
    if (!suspended.has(full)) suspended.set(full, entry);
    entry.listeners.add(rerender);
    entry.ahead = false;
    return () => entry.listeners.delete(rerender);
  }, [full, e]);
  use(e.promise);
  return e.data;
}

/** The value as it was while a new one says the same, so that nothing is worked out again for data that was only read again. */
export function useSteady(value) {
  const kept = useRef(value);
  if (kept.current !== value && JSON.stringify(kept.current) !== JSON.stringify(value)) kept.current = value;
  return kept.current;
}

/** Debounce a changing value (for search-as-you-type and live previews). */
export function useDebounced(value, ms) {
  const [v, setV] = useState(value);
  useEffect(() => { const t = setTimeout(() => setV(value), ms); return () => clearTimeout(t); }, [value, ms]);
  return v;
}
