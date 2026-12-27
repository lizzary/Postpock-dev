import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { NOTE_LIMITS } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { habit } from '../../lib/habit.js';
import { bringKeyboard } from '../../lib/keyboard.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { PENS, PEN_WIDTH, boundsOf } from './ink.js';
import { Mark, Marks } from './Marks.jsx';
import { NoteDock } from './NoteDock.jsx';
import { fitIn } from './useZoom.js';
import s from './NoteLayer.module.css';

const CARD = { w: 212, h: 74 };  // px: a text box, about, before anything is written in it
const EDGE = 10, TOP = 64, FOOT = 72;                                // px it keeps from the sides of the window, from what is above and from the tools below
const LEAST = 6;                 // px the pointer has to go for a stroke; anything less was a click
const REACH = 20;                // px a finger may miss a mark by
const DESK = { w: 1440, h: 860 }; // a larger screen, on which the text boxes of a phone get their places
const penHabit = habit('pen', 'yellow'), knowsHow = habit('knowsNotes', false);
const newId = () => crypto.randomUUID?.() ?? `n${Date.now()}${Math.random()}`;
const between = (v, lo, hi) => Math.min(Math.max(lo, hi), Math.max(lo, v));

/**
 * Where the text box for some marks goes, in shares of the picture: level with them beside the picture, or else beside
 * the marks; further up or down where another one is in the way already.
 */
function spotFor(marks, rect, room, taken) {
  const b = boundsOf(marks) ?? { x0: 0.5, x1: 0.5, y0: 0.4, y1: 0.4 }, x0 = rect.left + b.x0 * rect.w, x1 = rect.left + b.x1 * rect.w;
  const level = between(rect.top + ((b.y0 + b.y1) / 2) * rect.h - 34, TOP, room.h - CARD.h - FOOT), sides = [rect.left - CARD.w - 18, rect.left + rect.w + 18];
  const columns = [...((b.x0 + b.x1) / 2 < 0.5 ? sides : sides.reverse()), x1 + 18, x0 - CARD.w - 18, EDGE, room.w - CARD.w - EDGE].filter((x) => x >= EDGE && x + CARD.w <= room.w - EDGE);
  const free = (x, y) => y >= TOP && y + CARD.h <= room.h - FOOT && !taken.some((o) => Math.abs(o.x - x) < CARD.w + 6 && y < o.y + o.h + 8 && o.y < y + CARD.h + 8);
  const near = (reach) => { for (const x of columns) for (let d = 0; d <= reach; d += 10) for (const y of [level + d, level - d]) if (free(x, y)) return [x, y]; return null; };
  const [x, y] = near(240) ?? near(room.h) ?? [columns[0], level];
  return { x: (x - rect.left) / rect.w, y: (y - rect.top) / rect.h };
}

/**
 * Writing on a picture. The left button draws; a text box appears beside what was drawn, and takes every further stroke
 * until something is written in it. The wheel and the right button zoom and move the picture meanwhile (see Stage).
 * Everything is saved on leaving, whichever way. On a phone there is no room for boxes: what is written stands in one at
 * the lower edge (see NoteDock), and a mark is touched to get to its text.
 * rect: where the picture is on the stage · room: { w, h } of the stage
 */
export function NoteLayer({ item, size, rect, room, onSave, onDone }) {
  const t = useT();
  const layer = useRef(null);
  const docked = useSmall();
  const [notes, setNotes] = useState(item.notes);
  const [active, setActive] = useState(null);             // the note that is worked on
  const [adding, setAdding] = useState(null);             // one that is drawn for, although it has its words already
  const [pen, setPen] = useState(penHabit.get);
  const [live, setLive] = useState(null);                 // the stroke under the pointer
  const [taught, setTaught] = useState(knowsHow.get);
  const heights = useRef(new Map());
  useEscape(true, onDone);

  const now = useRef(null);
  now.current = { notes, onSave };
  useEffect(() => { const first = now.current.notes; return () => { const { notes: last, onSave: save } = now.current; if (last !== first) save(last); }; }, []);

  // ---------------------------------------------------------------- one step back, one step on
  const [past, setPast] = useState([]), [future, setFuture] = useState([]);
  const typing = useRef(null);                            // a text counts as one step, however long it takes
  const step = (next) => { typing.current = null; setPast((p) => [...p, notes]); setFuture([]); setNotes(next); };
  const undo = () => { if (!past.length) return; typing.current = null; setFuture((f) => [notes, ...f]); setNotes(past.at(-1)); setPast((p) => p.slice(0, -1)); };
  const redo = () => { if (!future.length) return; typing.current = null; setPast((p) => [...p, notes]); setNotes(future[0]); setFuture((f) => f.slice(1)); };
  const write = (id, text) => {
    if (typing.current !== id) { typing.current = id; setPast((p) => [...p, notes]); setFuture([]); }
    setNotes((cur) => cur.map((n) => (n.id === id ? { ...n, text } : n)));
  };
  useEffect(() => {
    const onKey = (e) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || !['z', 'y'].includes(e.key.toLowerCase())) return;
      if (e.target.matches('textarea') && e.target.value) return;                      // the text has its own steps
      e.preventDefault();
      if (e.key.toLowerCase() === 'y' || e.shiftKey) redo(); else undo();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  // ---------------------------------------------------------------- where things are
  const desk = useMemo(() => { const { w, h } = fitIn(size, DESK, 22); return { room: DESK, rect: { w, h, left: (DESK.w - w) / 2, top: (DESK.h - h) / 2 } }; }, [size.width, size.height]); // eslint-disable-line react-hooks/exhaustive-deps
  const at = docked ? desk : { rect, room };
  const placed = notes.map((n) => ({ id: n.id, x: between(at.rect.left + n.x * at.rect.w, EDGE, at.room.w - CARD.w - EDGE), y: between(at.rect.top + n.y * at.rect.h, TOP, at.room.h - CARD.h - EDGE), h: heights.current.get(n.id) ?? CARD.h }));
  const full = notes.length >= NOTE_LIMITS.boxes;
  const refuse = () => toast(t('notes.full', { n: NOTE_LIMITS.boxes }), { tone: 'warn' });
  const add = (marks) => {
    const note = { id: newId(), text: '', marks, ...spotFor(marks, at.rect, at.room, placed) };
    step([...notes, note]);
    setActive(note.id);
    setAdding(null);
    return note.id;
  };
  const remove = (id) => { step(notes.filter((n) => n.id !== id)); if (active === id) setActive(null); };

  // ---------------------------------------------------------------- drawing
  const stroke = useRef(null);
  const focus = (id) => requestAnimationFrame(() => layer.current?.querySelector(`[data-note="${id}"] textarea`)?.focus({ preventScroll: true }));
  const box = () => { if (full) { refuse(); return; } bringKeyboard(); focus(add([])); };
  const width = (docked ? PEN_WIDTH * 0.75 : PEN_WIDTH) / rect.w;
  const touched = (e) => { const [x, y] = shareAt(e), dx = REACH / rect.w, dy = REACH / rect.h; return notes.findLast((n) => { const b = boundsOf(n.marks); return b && x > b.x0 - dx && x < b.x1 + dx && y > b.y0 - dy && y < b.y1 + dy; }); };
  const shareAt = (e) => { const r = layer.current.getBoundingClientRect(); return [(e.clientX - r.left - rect.left) / rect.w, (e.clientY - r.top - rect.top) / rect.h]; };
  const onPointerDown = (e) => {
    if (e.target.closest('[data-own]')) return;
    if (stroke.current) { stroke.current = null; setLive(null); return; }            // a second finger: the picture is being moved
    if (e.button !== 0) return;
    e.preventDefault();                                    // the text box that is written in keeps the focus
    e.currentTarget.setPointerCapture(e.pointerId);
    stroke.current = { x: e.clientX, y: e.clientY, far: 0, points: shareAt(e), touch: e.pointerType !== 'mouse' };
  };
  const onPointerMove = (e) => {
    const p = stroke.current;
    if (!p) return;
    p.far = Math.max(p.far, Math.hypot(e.clientX - p.x, e.clientY - p.y));
    for (const each of e.nativeEvent.getCoalescedEvents?.() ?? [e]) p.points.push(...shareAt(each));
    if (p.far >= LEAST) setLive({ pen, width, points: p.points.slice() });
  };
  const onPointerUp = (e) => {
    const p = stroke.current;
    stroke.current = null;
    setLive(null);
    if (!p || e.type === 'pointercancel') return;
    if (p.far < LEAST) { setActive(docked ? touched(e)?.id ?? null : null); setAdding(null); document.activeElement?.blur(); return; }
    if (!taught) { knowsHow.set(true); setTaught(true); }
    const mark = { pen, width, points: p.points.map((v) => Math.round(v * 1e4) / 1e4) };
    const own = notes.find((n) => n.id === active && (!n.text.trim() || n.id === adding));
    if (own) { step(notes.map((n) => (n === own ? { ...n, marks: [...n.marks, mark] } : n))); if (!p.touch) focus(own.id); return; }
    if (full) { refuse(); return; }
    const id = add([mark]);
    if (!p.touch) focus(id);
  };

  const pens = (
    <div className={s.pens} role="radiogroup" aria-label={t('notes.pen')}>
      {Object.entries(PENS).map(([name, colour]) => <button key={name} type="button" role="radio" aria-checked={pen === name} aria-label={t(`notes.pens.${name}`)} title={t(`notes.pens.${name}`)} style={{ '--pen': colour }} onClick={() => { setPen(name); penHabit.set(name); }} />)}
    </div>
  );
  const liveMark = useMemo(() => live && <Mark mark={live} W={size.width} H={size.height} />, [live, size.width, size.height]);
  return (
    <div ref={layer} className={s.layer} onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp}>
      <div className={s.picture} style={{ left: rect.left, top: rect.top, width: rect.w, height: rect.h }}><Marks notes={notes} size={size} share={rect.w / size.width} active={docked ? active : null}>{liveMark}</Marks></div>
      {!docked && <svg className={s.lines} aria-hidden="true">
        {notes.map((n, i) => {
          const b = boundsOf(n.marks), card = placed[i];
          if (!b) return null;
          const x0 = rect.left + b.x0 * rect.w, x1 = rect.left + b.x1 * rect.w, y = rect.top + ((b.y0 + b.y1) / 2) * rect.h, right = card.x > x1, left = card.x + CARD.w < x0;
          if (!right && !left) return null;
          const from = right ? x1 + 4 : x0 - 4, to = right ? card.x : card.x + CARD.w, bend = (to - from) / 2;
          const d = `M${from} ${y}C${from + bend} ${y} ${to - bend} ${card.y + 18} ${to} ${card.y + 18}`;
          return <g key={n.id} data-on={n.id === active}><path d={d} /><path d={d} /></g>;
        })}
      </svg>}
      {!docked && notes.map((n, i) => (
        <Card key={n.id} note={n} n={i + 1} at={placed[i]} active={n.id === active} adding={n.id === adding} onHeight={(h) => heights.current.set(n.id, h)}
          onActive={() => { setActive(n.id); if (adding !== n.id) setAdding(null); }} onWrite={(text) => write(n.id, text)} onRemove={() => remove(n.id)} onMark={() => { setActive(n.id); setAdding(adding === n.id ? null : n.id); }}
          onMove={(x, y) => setNotes((cur) => cur.map((m) => (m.id === n.id ? { ...m, x: (x - rect.left) / rect.w, y: (y - rect.top) / rect.h } : m)))} onMoved={() => { typing.current = null; setPast((p) => [...p, notes]); setFuture([]); }} />
      ))}

      {docked ? (
        <NoteDock notes={notes} active={active} adding={adding} full={full} taught={taught} pens={pens} can={{ undo: past.length > 0, redo: future.length > 0 }} onUndo={undo} onRedo={redo} onBox={box} onDone={onDone}
          onPick={(id) => { setActive(id); setAdding(null); }} onWrite={write} onRemove={remove} onMark={(id) => setAdding(adding === id ? null : id)} />
      ) : <div className={s.bar} data-own="">
        {!taught && !matchMedia('(hover: none) and (pointer: coarse)').matches && <ul className={s.how} aria-hidden="true">{['draw', 'zoom', 'pan'].map((k) => <li key={k}><Mouse part={k} />{t(`notes.how.${k}`)}</li>)}</ul>}
        {pens}
        <span className={s.sep} />
        <IconButton icon="undo" tone="art" size="sm" label={t('common.undo')} placement="top" disabled={!past.length} onClick={undo} />
        <IconButton icon="redo" tone="art" size="sm" label={t('editor.redo')} placement="top" disabled={!future.length} onClick={redo} />
        <IconButton icon="text-box" tone="art" size="sm" label={t('notes.box')} placement="top" onClick={box} />
        <span className={`${s.count} num`} data-full={full}>{t('notes.count', { n: notes.length, most: NOTE_LIMITS.boxes })}</span>
        <Button variant="primary" tone="art" size="sm" icon="check" onClick={onDone}>{t('notes.done')}</Button>
      </div>}
    </div>
  );
}

/** A text box: a label like those beside the pictures of a gallery, with the number of what it is about. */
function Card({ note, n, at, active, adding, onActive, onWrite, onRemove, onMark, onMove, onMoved, onHeight }) {
  const t = useT();
  const card = useRef(null), field = useRef(null), grab = useRef(null);
  useLayoutEffect(() => {
    field.current.style.height = 'auto';
    field.current.style.height = `${field.current.scrollHeight}px`;
    onHeight(card.current.offsetHeight);
  });
  const down = (e) => {
    if (e.target.closest('button')) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    grab.current = { dx: e.clientX - at.x, dy: e.clientY - at.y, moved: false };
    onActive();
  };
  const move = (e) => { const g = grab.current; if (!g) return; if (!g.moved) { g.moved = true; onMoved(); } onMove(e.clientX - g.dx, e.clientY - g.dy); };
  return (
    <div ref={card} className={s.card} data-own="" data-own-focus="" data-note={note.id} data-active={active} style={{ transform: `translate(${at.x}px, ${at.y}px)`, width: CARD.w }} onFocus={onActive}>
      <div className={s.head} title={t('notes.move')} onPointerDown={down} onPointerMove={move} onPointerUp={() => { grab.current = null; }} onPointerCancel={() => { grab.current = null; }}>
        <b className="num">{n}</b>
        <button type="button" aria-pressed={adding} title={t('notes.how.draw')} aria-label={t('notes.how.draw')} onClick={onMark}><Icon name="brush" size={15} /></button>
        <button type="button" title={t('notes.remove')} aria-label={t('notes.remove')} onClick={onRemove}><Icon name="trash" size={15} /></button>
      </div>
      <textarea ref={field} rows={1} value={note.text} maxLength={NOTE_LIMITS.box} placeholder={t('notes.write')} aria-label={`${t('notes.title')} ${n}`} data-scrolls="" onChange={(e) => onWrite(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); e.currentTarget.blur(); } }} />
      {note.text.length > NOTE_LIMITS.box - 50 && <span className={`${s.letters} num`} data-full={note.text.length >= NOTE_LIMITS.box}>{note.text.length} / {NOTE_LIMITS.box}</span>}
    </div>
  );
}

/** A mouse with the part of it that does something. */
const Mouse = ({ part }) => (
  <svg width="18" height="24" viewBox="0 0 18 24" fill="none" stroke="currentColor" strokeWidth="1.4">
    {part === 'draw' && <path d="M9 1.5A7 7 0 0 0 2 8.5V10h7Z" fill="var(--star)" stroke="none" />}
    {part === 'pan' && <path d="M9 1.5A7 7 0 0 1 16 8.5V10H9Z" fill="var(--star)" stroke="none" />}
    <rect x="2" y="1.5" width="14" height="21" rx="7" /><path d="M2 10h14M9 1.5V10" />
    {part === 'zoom' && <rect x="7.3" y="3.8" width="3.4" height="5" rx="1.7" fill="var(--star)" stroke="var(--star)" />}
  </svg>
);
