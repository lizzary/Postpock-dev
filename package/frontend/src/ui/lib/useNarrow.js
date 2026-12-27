import { useSyncExternalStore } from 'react';

const watching = (query) => [(fn) => { const m = matchMedia(query); m.addEventListener('change', fn); return () => m.removeEventListener('change', fn); }, () => matchMedia(query).matches];
const [watchNarrow, narrow] = watching('(max-width: 700px)'), [watchSmall, small] = watching('(max-width: 700px), (max-height: 500px) and (pointer: coarse)');
export const isNarrow = narrow;
/** A phone, or a window as narrow as one, for what a style sheet with the same query cannot decide on its own. */
export const useNarrow = () => useSyncExternalStore(watchNarrow, narrow);
/** The same, also when the phone lies on its side. */
export const useSmall = () => useSyncExternalStore(watchSmall, small);
/** Is this used with a finger? Then there is no Escape key and no keyboard until a field asks for one. */
export const isTouch = () => matchMedia('(pointer: coarse)').matches;
