import { useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useMediaItems } from '../../../bridge/index.js';
import { calm } from '../../lib/motion.js';
import { heightFor, useNear } from '../../lib/useNear.js';
import { Section } from './Section.jsx';
import { filesBetween, layWalls, placeIn } from './wallLayout.js';
import s from './Walls.module.css';

const GLIDE = { duration: 460, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' };
const SAME = 1500;               // ms: for so long after a change it is still the same that is looked at, so that there and back again ends where it began
const NONE = new Set();

/**
 * The walls of a page, one under the other. However many files that are, only those near the window are on it: where all others hang
 * is known from their proportions, and what else there is to know of a file is read when it comes near.
 * found, sections: see layPage · columns, view: how they hang · headed: every wall has a heading · covered(): px at the top of the window that are
 * under the bars · fresh: they come in one after the other · the rest: see Section
 * ref: { hold(id): to be called before they are hung in another way: this file, or what is in the middle of the window, stays there, and everything
 * glides to its new place, lookedAt(): the file in the middle, null while the first row is in view, reveal(id, then): have a file in view, if it is on this page; then(its element) }
 */
export function Walls({ ref, found, sections, width, columns, view, headed, covered, fresh, on, ...rest }) {
  const box = useRef(null);
  const [near, look] = useNear(box);
  const [lost, setLost] = useState({ of: found, ids: NONE }), gone = lost.of === found ? lost.ids : NONE;
  const laid = useMemo(() => layWalls(found, sections, { headed, gone, width, columns, crop: view.crop, titled: view.titles, tallest: Math.max(420, innerHeight * 0.92) }),
    [found, sections, headed, gone, width, columns, view.crop, view.titles]);
  const here = useMemo(() => laid.walls.filter((w) => w.y < near[1] && w.y + w.height > near[0]).map((wall) => ({ wall, range: filesBetween(wall, near) })), [laid, near]);
  const ids = useMemo(() => here.flatMap(({ wall, range }) => (wall.rows ? [] : wall.files.slice(...range).map((f) => found.ids[f.i]))), [here, found]);
  const get = useMediaItems(ids);
  // what was deleted elsewhere leaves no gap, also while the walls are kept as they are (see useStill)
  const more = ids.filter((id) => get(id) === null);
  if (more.length) setLost({ of: found, ids: new Set([...gone, ...more]) });

  // ---------------------------------------------------------------- what is looked at stays where it is
  const held = useRef(null), looked = useRef(null), gliding = useRef([]);
  const now = useRef(null);
  useLayoutEffect(() => { now.current = { found, laid, covered }; });
  const api = useMemo(() => {
    const topOf = () => box.current.getBoundingClientRect().top;
    const middle = ({ top, height }) => topOf() + top + height / 2;
    const whereIs = (id) => { const { found: { ids: all }, laid: walls } = now.current, i = all.indexOf(id); return i < 0 ? null : placeIn(walls, i); };
    /** The file in the middle of the window: { id, y: where its middle is }, without an id at the beginning of the walls. */
    const lookAt = () => {
      const time = performance.now(), was = looked.current;
      if (!(was?.until > time && Math.abs(scrollY - was.scroll) < 2 && (!was.id || whereIs(was.id)))) {
        const over = now.current.covered(), at = [innerWidth / 2, (over + innerHeight) / 2];
        const far = (r) => Math.hypot(r.left + r.width / 2 - at[0], r.top + r.height / 2 - at[1]);
        const files = topOf() > over - 12 ? [] : [...box.current.querySelectorAll('[data-pick]')].map((el) => [el.dataset.pick, far(el.getBoundingClientRect())]);
        const [id = null] = files.length ? files.reduce((a, b) => (b[1] < a[1] ? b : a)) : [];
        looked.current = { id, y: id && middle(whereIs(id)), scroll: scrollY };
      }
      looked.current.until = time + SAME;
      return looked.current;
    };
    return {
      whereIs, middle, lookAt,
      hold: (id) => {
        const place = id && whereIs(id);
        held.current = { at: place ? { id, y: middle(place) } : lookAt(), from: new Map(calm() ? [] : [...box.current.querySelectorAll('[data-glide]')].map((el) => [el.dataset.glide, el.getBoundingClientRect()])) };
      },
      lookedAt: () => lookAt().id,
      reveal: (id, then) => {
        const place = whereIs(id);
        if (!place) return false;
        const over = now.current.covered(), y = topOf() + place.top, room = innerHeight - over - 20;
        if (y < over + 34 || y + place.height > innerHeight - 20) window.scrollBy(0, y - over - Math.max(34, (room - place.height) / 2));
        look();
        const arrive = (frames) => { const el = box.current?.querySelector(`[data-pick="${CSS.escape(id)}"]`); if (el) then(el); else if (frames) requestAnimationFrame(() => arrive(frames - 1)); };
        requestAnimationFrame(() => arrive(12));       // somewhere else it has to be drawn first
        return true;
      },
    };
  }, [look]);
  useImperativeHandle(ref, () => api, [api]);
  useLayoutEffect(() => {
    const change = held.current;
    if (!change) return;
    const { at, from } = change;
    if (!change.placed) {
      change.placed = true;
      const place = at.id && api.whereIs(at.id);
      if (place) window.scrollBy(0, api.middle(place) - at.y);
      at.scroll = scrollY;
      if (look()) return;        // what is near the window from there is drawn first
    }
    held.current = null;
    for (const a of gliding.current) a.cancel();
    const seen = (r) => r.bottom > 0 && r.top < innerHeight;
    const moves = [...box.current.querySelectorAll('[data-glide]')].map((el) => [el, from.get(el.dataset.glide), el.getBoundingClientRect()]).filter(([, a, b]) => a && (seen(a) || seen(b)));
    gliding.current = moves.map(([el, a, b]) => el.animate([
      { transform: `translate(${a.left - b.left}px, ${a.top - b.top}px)`, width: `${a.width}px`, height: `${a.height}px` }, { transform: 'none', width: `${b.width}px`, height: `${b.height}px` },
    ], GLIDE));
  });
  const acts = useMemo(() => ({ ...on, reveal: api.reveal }), [on, api]);
  return (
    <div ref={box} className={s.walls} data-fresh={fresh} style={{ height: heightFor(laid.height) }}>
      {here.map(({ wall, range }) => <Section key={wall.group?.author?.id ?? wall.group?.month ?? wall.group?.way ?? 'all'} wall={wall} range={range} found={found} get={get} view={view} on={acts} {...rest} />)}
    </div>
  );
}
