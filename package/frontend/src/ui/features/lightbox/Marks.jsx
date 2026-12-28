import { memo, useMemo } from 'react';
import { PENS, boundsOf, strokePath } from './ink.js';
import s from './Marks.module.css';

/** One stroke, with a dark edge that keeps it apart from whatever is under it. */
export const Mark = memo(function Mark({ mark, W, H }) {
  const d = useMemo(() => strokePath(mark, W, H), [mark, W, H]);
  return <path d={d} fill={mark.color ?? PENS[mark.pen] ?? PENS.yellow} strokeWidth={mark.width * W * 0.34} />;
});

const BADGE = 11.5;              // px on the screen, however large the picture is shown
/**
 * What is drawn on a picture, over the whole of it, with the number of its note. size: of the picture · share: px of the
 * screen for one of the picture · hot: the id of a note to bring out · active: of the one that is worked on · children: more strokes
 */
export function Marks({ notes, size: { width: W, height: H }, share, hot, active, children }) {
  const r = BADGE / share;
  return (
    <svg className={s.marks} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true" data-hot={!!hot}>
      {notes.map((n, i) => {
        const at = boundsOf(n.marks), x = at && Math.min(W - r, Math.max(r, at.x0 * W - r * 0.4)), y = at && Math.min(H - r, Math.max(r, at.y0 * H - r * 0.4));
        return at && (
          <g key={n.id} data-on={hot === n.id}>
            {n.marks.map((m, k) => <Mark key={k} mark={m} W={W} H={H} />)}
            <g className={s.number} data-active={active === n.id || undefined}><circle cx={x} cy={y} r={r} /><text x={x} y={y} dy="0.36em" fontSize={r * 1.25}>{i + 1}</text></g>
          </g>
        );
      })}
      {children}
    </svg>
  );
}
