// Hash routing: #/ · #/author/:id · #/post/:id · #/favorites · #/stats and #/multimedia, each also for a part: …/platform/:id, …/author/:id
// Works from any folder the Go service serves the build from, and keeps back/forward native.
import { startTransition, useEffect, useState } from 'react';
import { onDataEvent } from '../bridge/index.js';
import { atPage, back, isHeld } from '../ui/lib/back.js';

/** The page an address stands for: { name, id? }, for the statistics and the multimedia page { name, platformId? | authorId? }. to: see navigate. */
export function routeOf(hash) {
  const [a, b, c] = hash.replace(/^#\/?/, '').split('/');
  if (a === 'author' && b) return { name: 'author', id: decodeURIComponent(b) };
  if (a === 'post' && b) return { name: 'post', id: decodeURIComponent(b) };
  if (a === 'favorites') return { name: 'favorites' };
  const part = c && (b === 'platform' || b === 'author') ? { [`${b}Id`]: decodeURIComponent(c) } : null;
  if (a === 'stats') return { name: 'stats', ...part, ...(part && { to: '[data-explorer]' }) };
  if (a === 'multimedia') return { name: 'multimedia', ...part };
  return { name: 'home' };
}
/** What makes it another page: all parts of the statistics are one, and so are those of the multimedia page. */
const keyOf = (r) => (r.id ? `${r.name}:${r.id}` : r.name);
/** The page in the address bar. */
export const currentRoute = () => routeOf(location.hash);

// Scroll positions per entry: a new navigation starts at the top, back/forward returns where you were.
// The app restores them itself: the browser's own restoration would scroll the page being left (to wherever the
// next page's position happens to fit), and the page transition would then start from the wrong place.
if ('scrollRestoration' in history) history.scrollRestoration = 'manual';
const scrolls = new Map();
let pushing = false;
let current = location.hash || '#/';
let returned = false;
let target = null;

onDataEvent((topic, data) => {
  if (topic !== 'reset') return;
  scrolls.clear();
  returned = false;
  pushing = false;
  target = null;
  if (!data?.lock) {
    current = '#/';
    history.replaceState(null, '', current);
  }
});

/** Was the page now showing reached by back / forward? Pages that return should not replay their entrance. */
export const cameBack = () => returned;

/**
 * to: a selector for the place on the page to arrive at; some addresses have one of their own. Without it a page opens
 * at its top, and one that is open already stays where it is, unless `to` is 'top'.
 */
export function navigate(path, { to = null } = {}) {
  const next = `#${path}`;
  if (next === current) { window.scrollTo({ top: 0, behavior: 'smooth' }); return; }
  scrolls.set(current, window.scrollY);
  pushing = true;
  target = to;
  // on a phone something is still open: its entry in the history (see lib/back.js) becomes that of the new page
  if (isHeld()) location.replace(next); else location.hash = path;
}

/**
 * Leave a page, because its subject is gone or with the arrow at its top. Back to where it was opened from, which is found as
 * it was left, if that `fits`; otherwise to `path`, in place of this page, so that no way leads back to it.
 */
export function leave(path, fits = (from) => from === path) {
  const from = history.state?.from;
  if (from && fits(from)) { back(); return; }
  atPage(() => {
    pushing = true;
    target = null;
    location.replace(`#${path}`);
  });
}

export function useRoute() {
  const [route, setRoute] = useState(() => { const r = currentRoute(); return { ...r, key: keyOf(r), scroll: 0 }; });
  useEffect(() => {
    const onChange = () => {
      if (!pushing) scrolls.set(current, window.scrollY); else history.replaceState({ from: current.slice(1) }, '');
      const r = currentRoute(), key = keyOf(r), stays = key === keyOf(routeOf(current));
      // the statistics stay where they are for every part; each part of the multimedia page is another wall, and is found again where it was left
      const scroll = stays && !target && (pushing || r.name !== 'multimedia') ? null : pushing ? 0 : scrolls.get(location.hash || '#/') ?? 0, to = pushing && target !== 'top' ? target ?? r.to : null;
      returned = !pushing;
      pushing = false;
      target = null;
      current = location.hash || '#/';
      startTransition(() => setRoute({ ...r, key, scroll, to }));
    };
    window.addEventListener('hashchange', onChange);
    return () => window.removeEventListener('hashchange', onChange);
  }, []);
  return route;
}

const partOf = ({ platformId, authorId } = {}) => (authorId ? `/author/${encodeURIComponent(authorId)}` : platformId ? `/platform/${encodeURIComponent(platformId)}` : '');
export const paths = {
  home: () => '/',
  author: (id) => `/author/${encodeURIComponent(id)}`,
  post: (id) => `/post/${encodeURIComponent(id)}`,
  favorites: () => '/favorites',
  /** The whole library, or { platformId } or { authorId }. */
  stats: (part) => `/stats${partOf(part)}`,
  /** The same for the multimedia page. */
  multimedia: (part) => `/multimedia${partOf(part)}`,
};

/** An in-app link. Modified clicks fall through to the browser. */
export function Link({ to, children, onClick, ref, ...rest }) {
  return (
    <a
      ref={ref}
      href={`#${to}`}
      onClick={(e) => {
        onClick?.(e);
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        navigate(to);
      }}
      {...rest}
    >
      {children}
    </a>
  );
}
