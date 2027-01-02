// Searching while somebody types: several ways to search, each of which is done in its own time.
import { useEffect, useMemo, useRef, useState } from 'react';
import { events, favorites, mediaSearch, search } from '../data/api/index.js';
import { loadMedia } from './media.js';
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
 * before: what this gave when it was last there. Whoever comes back to the same question finds that again, while it is looked up once more
 */
function useRunning(one, query, { idle, forget, concerns }, before = null) {
  const asked = query && JSON.stringify(query);
  const [state, setState] = useState(asked && before?.question === asked ? before : idle);
  const resumed = useRef(state.question);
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
        // A picture can arrive first, and a missing model can leave no methods at all.
        const begun = found.done || found.ways.some((w) => w.state === 'done' || w.state === 'failed');
        setState((cur) => (begun ? { ...about, found } : { ...cur, found: { ...cur.found, ways: found.ways, done: false } }));
        if (!busy) rest = setTimeout(() => { rest = 0; if (changed) ask(true); }, REST);
      });
    };
    ask(resumed.current === asked);
    resumed.current = null;
    const quit = events.subscribe((topic) => {
      if (topic !== 'refresh' && !concerns(topic, now)) return;
      if (busy || rest) changed = true; else ask(true);
    });
    return () => { quit(); stop(); clearTimeout(rest); };
  }, [asked, one, idle, forget, concerns]);
  return state;
}
const useWords = (text) => useDebounced(text.trim(), 140);
// with no field chosen every one is searched, and pictures too
const inPictures = ({ title, body, image, files, notes }) => image || !(title || body || files || notes);
const indexCounts = (topic, query, fields) => topic === 'indexStatus' && (query.fuzzy || query.picture || inPictures(fields));

const LIBRARY = {
  idle: { question: null, text: '', picture: null, found: { ...OVER, platforms: [], authors: [], posts: [], total: 0, similar: 0, scenes: [], images: [] } },
  forget: (found) => ({ ...found, images: [], searched: null }),
  concerns: (topic, query) => topic === 'library' || topic === 'settings' || indexCounts(topic, query, query.domains),
};
/** The whole library (see api.search). */
export function useSearch(text, domains, { fuzzy = false, picture = null, open, authors } = {}) {
  const words = useWords(text);
  const result = useRunning(search, open && (words || picture) ? { text: words, domains, fuzzy, picture } : null, LIBRARY);
  // The scope picker already has the directory. Reuse it for counts and avatars
  // without delaying the first result or fetching details for every hit.
  const directory = useMemo(() => new Map(authors?.map((a) => [a.id, a])), [authors]);
  return useMemo(() => {
    const { found } = result;
    const withAuthor = (row) => ({ ...row, author: directory.get(row.author.id) ?? row.author });
    return { ...result, found: {
      ...found, authors: found.authors.map((a) => ({ ...a, ...directory.get(a.id) })),
      posts: found.posts.map(withAuthor), images: found.images.map(withAuthor), scenes: found.scenes.map(withAuthor),
    } };
  }, [directory, result]);
}

const FAVORITES = {
  idle: { question: null, text: '', picture: null, found: { ...OVER, hits: [] } },
  forget: (found) => ({ ...found, hits: found.hits.filter((h) => h.way !== 'picture'), searched: null }),
  concerns: (topic, query) => topic === 'library' || topic === 'settings' || topic === 'favorites' || indexCounts(topic, query, query.fields),
};
/** Only the favorites (see api.favorites). */
export function useFavoritesSearch(text, fields, { fuzzy = false, picture = null } = {}) {
  const words = text.trim(); // SearchField already debounces after composition ends.
  return useRunning(favorites.search, words || picture ? { text: words, fields, fuzzy, picture } : null, FAVORITES);
}

const AHEAD = 24;              // files of every way that are read before it is told that they were found
const MEDIA = {
  idle: { question: null, text: '', picture: null, found: { ...OVER, ids: [], ratios: [], starts: [], groups: [], moments: {}, reasons: {}, titles: {}, platforms: [], authors: [] } },
  forget: (found) => found,                 // the files of the picture before hang there until those of the new one are found
  concerns: (topic, query) => topic === 'library' || topic === 'settings' || (query.unindexed && topic === 'index') || indexCounts(topic, query, query.fields),
};
/** …so that what was found is there as a whole, and does not come in file by file. */
const mediaFiles = {
  run(query, tell) {
    let latest = 0;
    const stop = mediaSearch.run(query, async (found) => {
      const turn = ++latest;
      await loadMedia(found.groups.flatMap(({ start, count }) => found.ids.slice(start, start + Math.min(count, AHEAD)))).catch(() => { /* they come in one by one then */ });
      if (turn === latest) tell(found);
    });
    return () => { latest = 0; stop(); };
  },
};
let left = null;               // what was found when the multimedia page was left
events.subscribe((topic) => { if (topic === 'reset') left = null; });
/**
 * The files of the multimedia page (see api.mediaSearch). query: { text, fields, platforms, authors, fuzzy, picture, kind, noted, unindexed }, null for nothing ·
 * authors: all there are → as useSearch, and pending: the results are not those of this query yet. found.parts: the platforms
 * and authors that are called by the words, with the number of their files
 */
export function useMediaSearch(query, authors) {
  const { platforms, authors: by, fields, ...rest } = query ?? {};
  const asked = query && { ...rest, fields: { ...fields, platforms, authors: by } };
  const result = useRunning(mediaFiles, asked, MEDIA, left);
  useEffect(() => { if (result.found.done) left = result; }, [result]);
  const found = useMemo(() => {
    const { platforms: called, authors: named } = result.found;
    const parts = [
      ...called.map((p) => ({ ...p, type: 'platform', count: authors?.reduce((n, a) => n + (a.platformId === p.id ? a.stats.media : 0), 0) })),
      ...named.map((id) => { const a = authors?.find((x) => x.id === id); return { ...a, type: 'author', count: a?.stats.media }; }),
    ];
    return { ...result.found, parts: parts.filter((x) => x.count) };
  }, [result.found, authors]);
  return { ...result, found, pending: !!asked && result.question !== JSON.stringify(asked) };
}
