import { CARD, tieOf } from './boxes.js';
import paper from './NoteLayer.module.css';
import s from './Labels.module.css';

/**
 * The text boxes of a picture as they were left beside its marks, to be read while its details are open. They belong to its
 * frame and go wherever that goes; when it is zoomed they only grow until they are as large as they were written. The list in
 * the details says the same to a screen reader, and can be reached with the keyboard.
 * frame: how the picture and its boxes are shown before it is zoomed (see fitWith) · z: how far it is zoomed · hot: the id of
 * a note to bring out, onHot(id) · onNote(note): one is pressed
 */
export function Labels({ notes, frame, z, hot, onHot, onNote }) {
  const k = Math.min(1, frame.scale * z) / z, wide = CARD.w * frame.scale, share = (v, of) => `${(v / of) * 100}%`;
  const labels = notes.map((note, i) => ({ note, n: i + 1, ...frame.spots[i] })).filter(({ note }) => note.text)
    // one that stands to the left of the picture holds on to it with its right side
    .map((l) => ({ ...l, away: l.x + wide / 2 < 0, now: l.x + wide / 2 < 0 ? l.x + wide - CARD.w * k : l.x }));
  return (
    <div className={s.labels} data-hot={!!hot} aria-hidden="true" onPointerLeave={() => onHot(null)}>
      <svg className={paper.lines} viewBox={`0 0 ${frame.w} ${frame.h}`} style={{ '--px': 1 / z }}>
        {labels.map(({ note, n, now, y }) => {
          const d = tieOf(note.marks, { left: 0, top: 0, w: frame.w, h: frame.h }, { x: now, y }, CARD.w * k, k);
          return d && <g key={n} data-on={note.id === hot}><path d={d} /><path d={d} /></g>;
        })}
      </svg>
      {labels.map(({ note, n, x, y, below, away }) => (
        <button key={n} type="button" tabIndex={-1} className={`${paper.card} ${s.label}`} data-on={note.id === hot} data-away={away}
          style={{ left: share(away ? x + wide - CARD.w : x, frame.w), top: share(y, frame.h), width: CARD.w, scale: `${frame.scale}`, transform: `scale(${k / frame.scale}) translateY(min(0px, ${below / frame.scale}px - 100%))` }}
          onPointerEnter={() => onHot(note.id)} onClick={() => onNote(note)}>
          <span className={paper.head}><b className="num">{n}</b></span>
          <span className={s.words}>{note.text}</span>
        </button>
      ))}
    </div>
  );
}
