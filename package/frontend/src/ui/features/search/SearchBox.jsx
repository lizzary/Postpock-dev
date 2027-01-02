import { useEffect, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { fuzzyHabit } from '../../lib/habit.js';
import { Icon } from '../../icons/Icon.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { Brought, Fields, Ways } from './parts.jsx';
import { SearchMark } from './SearchProgress.jsx';
import s from './SearchBox.module.css';

const REST = 140;                // ms without another letter, as in the large one

/**
 * The search box of the library (SearchPalette.jsx) in a page that is a list itself: what is found takes its place. It searches in the same
 * ways, but only what the page is about, so there are no platforms and authors to choose. At rest it is a field among the tools of the page,
 * and in use as wide as the element it is in, over whatever is beside it.
 * label: what it says while it is empty · fields: see Fields · within: the part of the library the page is about, { mark, name, onLeave }, null for all of it ·
 * state: { text, fields, fuzzy, like: { url, name } }, set(patch) · ways: how far the search is · can: { text, image }, the index models that
 * work, onRefused(what) when one is missing · onPicture(), onPaste(event): see usePictureIntake · onDone(words): on to what is found for them
 */
export function SearchBox({ label, fields, within, state, set, ways, can, onRefused, onPicture, onPaste, onDone }) {
  const t = useT();
  const box = useRef(null), input = useRef(null);
  const [open, setOpen] = useState(false);
  const { like } = state, fuzzy = state.fuzzy && can.text;

  // what is typed is searched for after a moment, and never in the middle of composing a character
  const [text, setText] = useState(state.text), [composing, setComposing] = useState(false);
  const sent = useRef(state.text);
  if (state.text !== sent.current) { sent.current = state.text; if (text !== state.text) setText(state.text); }        // changed from outside
  const send = (words) => { if (words !== sent.current) { sent.current = words; set({ text: words }); } };
  const latest = useRef(send);
  latest.current = send;
  useEffect(() => {
    if (composing) return undefined;
    const timer = setTimeout(() => latest.current(text), REST);
    return () => clearTimeout(timer);
  }, [text, composing]);

  const close = () => { setOpen(false); input.current.blur(); };
  useEscape(open, close);
  useEffect(() => {
    if (!open) return undefined;
    const outside = (e) => { if (!box.current.contains(e.target)) setOpen(false); };
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('focusin', outside);
    return () => { document.removeEventListener('pointerdown', outside, true); document.removeEventListener('focusin', outside); };
  }, [open]);

  const onKey = (e) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Backspace' && !text && like) { e.preventDefault(); set({ like: null }); }
    else if ((e.key === 'Enter' || e.key === 'ArrowDown') && (text.trim() || like)) { e.preventDefault(); send(text); close(); onDone(text.trim()); }
  };
  // why something does not work is said under the tools
  const refuse = (what) => { close(); onRefused(what); };
  const toggleFuzzy = () => { if (!can.text) { refuse('fuzzy'); return; } onRefused(null); fuzzyHabit.set(!fuzzy); set({ fuzzy: !fuzzy }); };
  return (
    <div ref={box} className={s.box} role="search" data-open={open}>
      <div className={s.field} onClick={(e) => { if (e.target === e.currentTarget) input.current.focus(); }}>
        <SearchMark ways={ways} size={17} className={s.lead} />
        {/* at rest it only says where; there it is easily pressed by somebody who wants to search */}
        {within && <button type="button" className={s.within} onClick={open ? within.onLeave : () => input.current.focus()} title={open ? t('multimedia.everywhere') : within.name} aria-label={open ? `${within.name}: ${t('multimedia.everywhere')}` : within.name}>{within.mark}<span>{within.name}</span><Icon name="close" size={12} /></button>}
        {like && can.image && <Brought picture={like} onClear={() => { set({ like: null }); input.current.focus(); }} />}
        <input ref={input} value={text} placeholder={like && can.image ? t('search.withImage') : label} aria-label={label} spellCheck={false} enterKeyHint="search"
          onFocus={() => setOpen(true)} onClick={() => setOpen(true)} onChange={(e) => { setText(e.target.value); setOpen(true); }} onKeyDown={onKey} onPaste={onPaste}
          onCompositionStart={() => setComposing(true)} onCompositionEnd={(e) => { setComposing(false); setText(e.target.value); }} />
        {text && <button type="button" className={s.clear} onClick={() => { setText(''); send(''); input.current.focus(); }} aria-label={t('common.clear')}><Icon name="close" size={13} /></button>}
        <span className={s.where}><Fields fields={fields} chosen={state.fields} onToggle={(id) => set({ fields: { ...state.fields, [id]: !state.fields[id] } })} /></span>
        <span className={s.ways}><Ways can={can} fuzzy={fuzzy} onFuzzy={toggleFuzzy} onPicture={() => (can.image ? onPicture() : refuse('image'))} /></span>
      </div>
    </div>
  );
}
