import { useEffect, useMemo, useRef, useState } from 'react';
import { useSettings } from '../../../bridge/index.js';
import { Painted, usePicture } from '../../art/land/Painted.jsx';
import { HEAD, SHELF, arrange, volumesFor } from '../../art/land/books.js';
import { hash, inPoly } from '../../art/starry/engine.js';
import s from './Books.module.css';

/** What it is painted with depends on where it is: a place marked data-night is dark in both themes. */
function useInks(box, slot) {
  const { theme } = useSettings();
  const [inks, setInks] = useState(null);
  // after the theme has been put on the page
  useEffect(() => {
    const css = getComputedStyle(box.current), of = (name) => css.getPropertyValue(name).trim();
    setInks({ colour: of(`--database-${slot}`), shade: of('--shade'), dusk: Number(of('--dusk')) });
  }, [box, slot, theme]);
  return inks;
}

/**
 * How a set is laid out (see arrange), and the place it takes: width, height, and where in it x = 0 is. On a shelf that is as wide as the set. A pile has
 * the same place however many are in it, and rises over it.
 */
function useSet(pose, seed, count, size, tied) {
  return useMemo(() => {
    const set = arrange(pose, seed, count, size, tied), width = pose === 'lying' ? size * 1.2 : Math.ceil(set.wide);
    return { ...set, width, height: Math.round(size * (pose === 'lying' ? 0.5 : 1 + HEAD)), left: pose === 'lying' ? width / 2 : 0 };
  }, [pose, seed, count, size, tied]);
}

// ------------------------------------------------------------------ in lines, or in plain colours
const path = (points) => points.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join('');
/** An outline as it is drawn with a pencil: every line goes a little too far. */
const drawn = (points) => points.map(([x, y], i) => {
  const [x2, y2] = points[(i + 1) % points.length], long = Math.hypot(x2 - x, y2 - y) || 1, far = Math.min(2.2, long * 0.07) / long, dx = (x2 - x) * far, dy = (y2 - y) * far;
  return path([[x - dx, y - dy], [x2 + dx, y2 + dy]]);
}).join('');

/** A set that is only drawn: what is going to be painted is drawn first. */
function Sketch({ set: { volumes, width, height, left } }) {
  return (
    <svg className={s.sketch} width={width} height={height} viewBox={`${-left} ${-height} ${width} ${height}`}>
      {volumes.map((v) => (
        <g key={v.nr}>
          {v.sides.map(({ is, points }) => <g key={is}><path className={s.paper} d={path(points) + 'Z'} /><path d={drawn(points)} /></g>)}
          <path className={s.faint} d={[0.1, 0.15, 0.68, 0.82].map((u) => path([v.back(u, 0.04), v.back(u, 0.96)])).join('')} />
        </g>
      ))}
    </svg>
  );
}

// ------------------------------------------------------------------ painted
/** A set that is painted, every volume on a canvas of its own. job: null while its paints are not known; the places are there already · lively: a volume that is touched gives way */
function Volumes({ set: { ground, volumes, tie, width, height, left }, job, rank, lively }) {
  const parts = [ground, ...volumes, ...(tie ? [tie] : [])], canvases = useRef([]);
  const there = usePicture(job, rank, (sheet, S) => {
    let x = 0;
    for (const [i, { w, h }] of parts.entries()) {
      const canvas = Object.assign(canvases.current[i], { width: Math.ceil(w * S), height: Math.ceil(h * S) });
      canvas.getContext('2d').drawImage(sheet, -x, 0);
      x += canvas.width;
    }
  });
  const [touched, setTouched] = useState(null);
  const touch = (e) => {
    const at = e.currentTarget.getBoundingClientRect(), x = e.clientX - at.left - left, y = e.clientY - at.top - height;
    setTouched(volumes.findLast((v) => v.sides.some((side) => inPoly(side.points, x, y)))?.nr ?? null);
  }, leave = () => setTouched(null);
  return (
    <span className={s.set} data-there={there} {...(lively && { 'data-lively': '', onPointerDown: touch, onPointerMove: touch, onPointerLeave: leave, onPointerCancel: leave, onPointerUp: (e) => e.pointerType !== 'mouse' && leave() })}>
      {!there && <svg className={s.plain} width={width} height={height} viewBox={`${-left} ${-height} ${width} ${height}`}>{volumes.map((v) => v.sides.map(({ is, points }) => <path key={v.nr + is} className={s[is]} d={path(points) + 'Z'} />))}</svg>}
      {parts.map(({ nr, middle, x, y, w, h }, i) => (
        <canvas key={i} ref={(el) => { canvases.current[i] = el; }} className={i ? s.volume : s.ground} data-volume={nr} data-touched={nr != null && nr === touched}
          style={{ left: left + x, top: height + y, width: w, height: h, '--nr': nr ?? volumes.length, transformOrigin: middle && `${middle[0] - x}px ${middle[1] - y}px` }} />
      ))}
    </span>
  );
}

/** The authors of a database that cannot be read, as far as its books are concerned. */
export const SOME = 5;
/** How many authors are in a database, for its books: undefined until that is known. contents: what useDatabaseContents gives */
export const authorsIn = ({ data, loading }, { id }) => data?.get(id)?.authors ?? (data && !loading ? SOME : undefined);

/**
 * A database as a set of books, see art/land/books.js. One that cannot be opened is only drawn, unless it is known to be there and only waits for another
 * version of PostPock: then it is tied up.
 * authors: how many are in it, see authorsIn · pose: 'standing' on a shelf, or 'lying' in a pile · size: how long a tall volume is, in px ·
 * most: no more volumes than that · lively: see Volumes · rank: see Painted
 */
export function Books({ database: { id, path: folder, slot, available, version }, authors, pose = 'standing', size, most = Infinity, lively, rank = 1 }) {
  const tied = !available && !!version && version.reason !== 'unknown';
  const box = useRef(null), inks = useInks(box, slot), seed = hash(id || folder) % 997, count = Math.min(most, volumesFor(available ? authors ?? 0 : SOME));
  const set = useSet(pose, seed, count, size, tied);
  return (
    <span ref={box} className={s.books} style={{ width: set.width, height: set.height, '--tone': `var(--database-${slot})` }} data-books={id} data-pose={pose} data-size={size} aria-hidden="true">
      {!available && !tied && <Sketch set={set} />}
      {(tied || (available && authors != null)) && <Volumes key={`${seed}/${count}/${tied}`} set={set} job={inks && { type: 'books', pose, seed, count, size, tied, ...inks }} rank={rank} lively={lively && !tied} />}
    </span>
  );
}

/** The place of one that is not there yet. */
export const NoBooks = ({ size, count = 3 }) => <span className={s.books} aria-hidden="true"><Sketch set={useSet('standing', 11, count, size)} /></span>;

const BOARD = 760;               // px: longer than any row, which shows as much of it as it is wide
/** The shelf they stand on, under whatever it is put into. nr: which one, so that they are not all the same · scale: 1 is as large as in the window */
export function Shelf({ nr = 0, scale = 1 }) {
  const box = useRef(null), inks = useInks(box, 0);
  return (
    <span ref={box} className={s.shelf} style={{ bottom: -11 * scale }} aria-hidden="true">
      {inks && <Painted w={BOARD} h={SHELF * scale} rank={2} job={{ type: 'shelf', w: BOARD, seed: nr % 5, scale, wood: '#b98a58', shade: inks.shade, dusk: inks.dusk * 2.4 }}><span className={s.wood} /></Painted>}
    </span>
  );
}
