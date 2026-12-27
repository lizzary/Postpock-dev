import { useLayoutEffect, useRef } from 'react';
import { NOTE_LIMITS } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import s from './NoteDock.module.css';

/**
 * Writing on a picture, on a phone: the notes by their numbers, the text of the one that is worked on, and the pens. It stands
 * at the lower edge or on the keyboard, and the stage ends where it begins (--dock).
 */
export function NoteDock({ notes, active, adding, full, taught, pens, can, onUndo, onRedo, onBox, onDone, onPick, onWrite, onRemove, onMark }) {
  const t = useT();
  const dock = useRef(null), field = useRef(null);
  const at = notes.findIndex((n) => n.id === active), note = notes[at];
  useLayoutEffect(() => {
    const { style } = dock.current.closest('[role="dialog"]'), measure = () => style.setProperty('--dock', `${dock.current.offsetHeight}px`);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(dock.current);
    return () => { ro.disconnect(); style.removeProperty('--dock'); };
  }, []);
  useLayoutEffect(() => {
    if (!field.current) return;
    field.current.style.height = 'auto';
    field.current.style.height = `${field.current.scrollHeight}px`;
  });
  return (
    <div ref={dock} className={s.dock} data-own="">
      <div className={s.notes}>
        {notes.map((n, i) => <button key={n.id} type="button" aria-pressed={n === note} aria-label={`${t('notes.title')} ${i + 1}`} data-empty={!n.text.trim()} onClick={() => onPick(n === note ? null : n.id)}><b className="num">{i + 1}</b></button>)}
        <IconButton icon="text-box" tone="art" label={t('notes.box')} onClick={onBox} />
        <span className={`${s.count} num`} data-full={full}>{!notes.length && !taught ? t('notes.how.touch') : t('notes.count', { n: notes.length, most: NOTE_LIMITS.boxes })}</span>
      </div>
      {note && (
        <div className={s.paper} data-own-focus="" data-note={note.id}>
          <textarea key={note.id} ref={field} rows={1} value={note.text} maxLength={NOTE_LIMITS.box} placeholder={t('notes.write')} aria-label={`${t('notes.title')} ${at + 1}`} data-scrolls="" onChange={(e) => onWrite(note.id, e.target.value)} />
          <button type="button" aria-pressed={adding === note.id} aria-label={t('notes.how.draw')} onClick={() => onMark(note.id)}><Icon name="brush" size={19} /></button>
          <button type="button" aria-label={t('notes.remove')} onClick={() => onRemove(note.id)}><Icon name="trash" size={19} /></button>
          {note.text.length > NOTE_LIMITS.box - 50 && <span className={`${s.letters} num`} data-full={note.text.length >= NOTE_LIMITS.box}>{note.text.length} / {NOTE_LIMITS.box}</span>}
        </div>
      )}
      <div className={s.tools}>
        {pens}
        <span className={s.sep} />
        <IconButton icon="undo" tone="art" label={t('common.undo')} disabled={!can.undo} onClick={onUndo} />
        <IconButton icon="redo" tone="art" label={t('editor.redo')} disabled={!can.redo} onClick={onRedo} />
        <Button variant="primary" tone="art" icon="check" onClick={onDone}>{t('notes.done')}</Button>
      </div>
    </div>
  );
}
