// Searching while somebody types: several ways to search, each of which is done in its own time.
import { useEffect, useState } from 'react';
import { events, search } from '../data/api/index.js';
import { useDebounced } from './query.js';

const REST = 1500;             // between two looks at a library that keeps changing, as it does during a sync
const IDLE = { question: null, text: '', picture: null, found: { ways: [], done: true, authors: [], posts: [], total: 0, similar: 0, scenes: [], images: [], searched: null } };

/**
 * → { question, text, found }
 * found: what there is so far, how far each way is, and whether that was all (see api.search). What was found for the words
 *   before stays until the new ones have been looked for; only `ways` and `done` are already about those.
 * question, text: what the results that are shown were found for. question: null as long as there are none
 */
export function useSearch(text, domains, { fuzzy = false, picture = null } = {}) {
  const words = useDebounced(text.trim(), 140);
  const asked = words || picture ? JSON.stringify({ text: words, domains, fuzzy, picture }) : null;
  const [state, setState] = useState(IDLE);
  useEffect(() => {
    if (!asked) { setState(IDLE); return undefined; }
    const query = JSON.parse(asked), about = { question: asked, text: query.text, picture: query.picture };
    let stop = () => {}, busy = false, changed = false, rest = 0;
    // pictures like another one say nothing about this one
    setState((cur) => (cur.picture === query.picture ? cur : { ...cur, picture: query.picture, found: { ...cur.found, images: [], searched: null } }));
    const ask = (quietly) => {
      stop();
      busy = true;
      changed = false;
      stop = search.run(query, (found) => {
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
      if (topic !== 'library' && topic !== 'settings' && !(topic === 'index' && (query.fuzzy || query.picture || query.domains.image))) return;
      if (busy || rest) changed = true; else ask(true);
    });
    return () => { quit(); stop(); clearTimeout(rest); };
  }, [asked]);
  return state;
}
