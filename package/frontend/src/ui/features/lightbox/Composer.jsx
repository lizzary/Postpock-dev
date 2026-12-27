import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { NOTE_LIMITS } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Button } from '../../components/controls.jsx';
import { Portal, useEscape } from '../../components/overlay.jsx';
import s from './Composer.module.css';

/** Writing down something about one moment: a title and, if there is more to say, a text. It stands over its place on the time line, or on a phone on the keyboard. */
export function Composer({ draft, onCancel, onSave }) {
  const t = useT();
  const fmt = useFormat();
  const [title, setTitle] = useState(draft.title), [text, setText] = useState(draft.text);
  const card = useRef(null), first = useRef(null), body = useRef(null);
  const [aside, setAside] = useState(0);                  // px it steps aside, to stay within the window
  const docked = useSmall();
  useLayoutEffect(() => {
    if (docked) return;
    const r = card.current.parentElement.getBoundingClientRect(), half = card.current.offsetWidth / 2;
    setAside(Math.max(12 - (r.left - half), 0) + Math.min(innerWidth - 12 - (r.left + half), 0));
  }, [docked]);
  useEffect(() => first.current.focus({ preventScroll: true }), []);
  useEscape(true, onCancel);
  const able = !!(title.trim() || text.trim());
  const save = () => { if (able) onSave({ id: draft.id, at: draft.at, title: title.trim(), text: text.trim() }); };
  const onKey = (e) => {
    if (e.nativeEvent.isComposing || e.key !== 'Enter') return;
    if (e.ctrlKey || e.metaKey) { e.preventDefault(); save(); } else if (e.target === first.current) { e.preventDefault(); body.current.focus(); }
  };
  const form = (
    <form ref={card} className={s.card} data-docked={docked} style={{ '--aside': `${aside}px` }} data-own-focus="" onSubmit={(e) => { e.preventDefault(); save(); }} onKeyDown={onKey} aria-label={t(draft.id ? 'notes.edit' : 'notes.add')}>
      <span className={`${s.at} num`}>{t('notes.addAt', { time: fmt.duration(draft.at) })}</span>
      <input ref={first} className={s.title} value={title} maxLength={NOTE_LIMITS.title} placeholder={t('notes.heading')} aria-label={t('notes.heading')} onChange={(e) => setTitle(e.target.value)} />
      <textarea ref={body} rows={3} value={text} maxLength={NOTE_LIMITS.text} placeholder={t('notes.text')} aria-label={t('notes.text')} onChange={(e) => setText(e.target.value)} />
      <div className={s.foot}>
        <Button variant="ghost" size="sm" onClick={onCancel}>{t('common.cancel')}</Button>
        <Button variant="primary" size="sm" icon="check" type="submit" disabled={!able}>{t('common.save')}</Button>
      </div>
    </form>
  );
  return docked ? <Portal>{form}</Portal> : form;
}
