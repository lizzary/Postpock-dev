// Searching while somebody types: several ways to search, each of which is done in its own time.
import { useEffect, useState } from 'react';
import { events, favorites, search } from '../data/api/index.js';
import { useDebounced } from './query.js';

const REST = 1500;             // between two looks at a library that keeps changing, as it does during a sync
const OVER = { ways: [], done: true, searched: null };

/**
 * one: what is searched ({ run(query, tell) }, see api.search) · query: null for nothing · idle: what there is as long as nothing is asked · forget(found):
 * what of it does not say anything about another picture · concerns(topic, query): may a change there have changed the answer?
 * → { question, text, found }
 * found: what there is so far, how far each way is, and whether that was all. What was found for the words
 *   before stays until the new ones have been looked for; only `ways` and `done` are already about those.
 * question, text: what the results that are shown were found for. question: null as long as there are none
 */
function useRunning(one, query, { idle, forget, concerns }) {
  const asked = query && JSON.stringify(query);
  const [state, setState] = useState(idle);
  useEffect(() => {
    if (!asked) { setState(idle); return undefined; }
    const now = JSON.parse(asked), about = { question: asked, text: now.text, picture: now.picture };
    let stop = () => {}, busy = false, changed = false, rest = 0;
    // pictures like another one say nothing about this one
    setState((cur) => (cur.picture === now.picture ? cur : { ...cur, picture: now.picture, found: forget(cur.found) }));
    const ask = (quietly) => {
      stop();
      busy = true;
      changed = false;
      stop = one.run(now, (found) => {
        busy = !found.done;
        // when the library has changed it is all looked up again, but nobody waits for that: it only takes its place in the end
        if (quietly && busy) return;
        const begun = ['done', 'failed'].includes(found.ways[0].state);       // the quickest comes first
        setState((cur) => (begun ? { ...about, found } : { ...cur, found: { ...cur.found, ways: found.ways, done: false } }));
        if (!busy) rest = setTimeout(() => { rest = 0; if (changed) ask(true); }, REST);
      });
    };
    ask(false);
    const quit = events.subscribe((topic) => {
      if (!concerns(topic, now)) return;
      if (busy || rest) changed = true; else ask(true);
    });
    return () => { quit(); stop(); clearTimeout(rest); };
  }, [asked, one, idle, forget, concerns]);
  return state;
}
const useWords = (text) => useDebounced(text.trim(), 140);
const indexCounts = (topic, query, images) => topic === 'index' && (query.fuzzy || query.picture || images);

const LIBRARY = {
  idle: { question: null, text: '', picture: null, found: { ...OVER, authors: [], posts: [], total: 0, similar: 0, scenes: [], images: [] } },
  forget: (found) => ({ ...found, images: [], searched: null }),
  concerns: (topic, query) => topic === 'library' || topic === 'settings' || indexCounts(topic, query, query.domains.image),
};
/** The whole library (see api.search). */
export function useSearch(text, domains, { fuzzy = false, picture = null } = {}) {
  const words = useWords(text);
  return useRunning(search, words || picture ? { text: words, domains, fuzzy, picture } : null, LIBRARY);
}

const FAVORITES = {
  idle: { question: null, text: '', picture: null, found: { ...OVER, hits: [] } },
  forget: (found) => ({ ...found, hits: found.hits.filter((h) => h.way !== 'picture'), searched: null }),
  concerns: (topic, query) => topic === 'library' || topic === 'settings' || topic === 'favorites' || indexCounts(topic, query, query.fields.image),
};
/** Only the favorites (see api.favorites). */
export function useFavoritesSearch(text, fields, { fuzzy = false, picture = null } = {}) {
  const words = useWords(text);
  return useRunning(favorites.search, words || picture ? { text: words, fields, fuzzy, picture } : null, FAVORITES);
}
