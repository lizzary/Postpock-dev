import { useSyncExternalStore } from 'react';

const QUERY = '(max-width: 700px)';
const watch = (fn) => { const m = matchMedia(QUERY); m.addEventListener('change', fn); return () => m.removeEventListener('change', fn); };
/** A phone, or a window as narrow as one, for what a style sheet with the same query cannot decide on its own. */
export const useNarrow = () => useSyncExternalStore(watch, () => matchMedia(QUERY).matches);
