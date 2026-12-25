// Code that arrives separately from the page: windows, and the text editor.
import { useEffect, useState } from 'react';

/**
 * deferred(() => import('./Thing.jsx')) → { module, load }; `module` is null until the code is here.
 * Not React.lazy: that suspends on its first render even when the code has long arrived, and React then holds the
 * reveal back for another 300 ms, so everything would open late the first time.
 */
export function deferred(fetchCode) {
  let loading = null;
  const self = {
    module: null,
    /** Fetch the code once; a failed attempt can be tried again. */
    load: () => (loading ??= fetchCode().then((m) => { self.module = m; }, (error) => { loading = null; throw error; })),
  };
  return self;
}

/** Fetch code ahead of its use, once the page has settled (after 2 s at the latest: a busy page may never be idle). */
export function warm(list) {
  const run = () => { for (const d of list) d.load().catch(() => { /* tried again when it is needed */ }); };
  if (!window.requestIdleCallback) { const id = setTimeout(run, 1000); return () => clearTimeout(id); }
  const id = requestIdleCallback(run, { timeout: 2000 });
  return () => cancelIdleCallback(id);
}

/** The module, or null until it has arrived. Fetches it when `wanted`; throws if that fails. */
export function useDeferred(source, wanted = true) {
  const { module, load } = source;
  const [, setArrived] = useState(!!module);
  const [error, setError] = useState(null);
  useEffect(() => {
    if (module || !wanted) return undefined;
    let alive = true;
    load().then(() => { if (alive) setArrived(true); }, (e) => { if (alive) setError(e); });
    return () => { alive = false; };
  }, [module, load, wanted]);
  if (error) throw error;
  return module;
}
