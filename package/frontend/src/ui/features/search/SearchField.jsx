import { useEffect, useMemo, useRef, useState } from 'react';
import { previewUrl } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { fuzzyHabit } from '../../lib/habit.js';
import { Icon } from '../../icons/Icon.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { Avatar } from '../../components/media.jsx';
import { Popover, Tooltip, useEscape } from '../../components/overlay.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { PlatformPicker } from '../../components/PlatformPicker.jsx';
import { SearchLanes, SearchMark } from './SearchProgress.jsx';
import s from './SearchField.module.css';

const MANY = 3;                  // platforms and authors that are named in the field; more are counted
const norm = (x) => (x || '').normalize('NFKC').toLowerCase();

/**
 * Searching a page: where (the platforms and authors in the field), for which words, by meaning, or for what looks
 * like a picture. Names of authors and platforms are offered while they are typed. The rest of the choices are out of
 * the way until the field is in use.
 * label: what is searched · fields: [{ id, icon, label }], the places where words can be looked for · platforms, authors: those there are to choose from ·
 * state: { text, fields: { [id]: true }, platforms: [id], authors: [id], fuzzy, like: { url, name } }, set(patch), setScope(platforms, authors) ·
 * ways: how far the search is · can: { text, image }, the index models that work, onRefused(what) when one is missing
 */
export function SearchField({ label, fields, platforms, authors, state, ways, set, setScope, can, onRefused, onPicture, onPaste }) {
  const t = useT();
  const box = useRef(null), input = useRef(null), platformBtn = useRef(null), authorBtn = useRef(null);
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(null);           // 'platforms' | 'authors'
  const [at, setAt] = useState(-1);                       // the suggestion that Enter would take
  const { platforms: inPlatforms, authors: byAuthors, like } = state;

  // what is typed is searched for after a moment, and never in the middle of composing a character
  const [text, setText] = useState(state.text), [composing, setComposing] = useState(false);
  const sent = useRef(state.text);
  if (state.text !== sent.current) { sent.current = state.text; if (text !== state.text) setText(state.text); }        // changed from outside
  useEffect(() => {
    if (text === sent.current || composing) return undefined;
    const id = setTimeout(() => { sent.current = text; set({ text }); }, 220);
    return () => clearTimeout(id);
  }, [text, composing, set]);

  const close = () => { setOpen(false); setPicking(null); setAt(-1); };
  useEscape(open, () => { close(); input.current.blur(); });
  useEffect(() => {
    if (!open) return undefined;
    const outside = (e) => { if (!box.current.contains(e.target) && !e.target.closest?.('[data-layer-keep]')) close(); };
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('focusin', outside);
    return () => { document.removeEventListener('pointerdown', outside, true); document.removeEventListener('focusin', outside); };
  }, [open]);

  const tokens = [
    ...platforms.filter((p) => inPlatforms.includes(p.id)).map((p) => ({ key: p.id, name: p.name, mark: <PlatformMark platform={p} size={17} />, drop: () => setScope(inPlatforms.filter((x) => x !== p.id), byAuthors) })),
    ...authors.filter((a) => byAuthors.includes(a.id)).map((a) => ({ key: a.id, name: a.name, mark: <Avatar src={a.avatar} name={a.name} size={19} />, drop: () => setScope(inPlatforms, byAuthors.filter((x) => x !== a.id)) })),
  ];
  const offers = useMemo(() => {
    const q = norm(text.trim());
    if (!q) return [];
    return [...platforms.filter((p) => norm(p.name).includes(q) && !inPlatforms.includes(p.id)).slice(0, 3).map((p) => ({ type: 'platform', ...p })),
      ...authors.filter((a) => norm(a.name).includes(q) && !byAuthors.includes(a.id)).slice(0, 5).map((a) => ({ type: 'author', ...a }))];
  }, [text, platforms, authors, inPlatforms, byAuthors]);
  /** What was typed was a name: look there, instead of for the word. */
  const take = (x) => {
    setText(''); sent.current = ''; setAt(-1);
    set({ text: '' });
    if (x.type === 'platform') setScope([...inPlatforms, x.id], byAuthors); else setScope(inPlatforms, [...byAuthors, x.id]);
    input.current.focus();
  };
  const onKey = (e) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Backspace' && !text && (like || tokens.length)) { e.preventDefault(); if (like) set({ like: null }); else tokens.at(-1).drop(); }
    else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && offers.length) { e.preventDefault(); setAt((i) => Math.min(offers.length - 1, Math.max(-1, i + (e.key === 'ArrowDown' ? 1 : -1)))); }
    else if (e.key === 'Enter' && offers[at]) { e.preventDefault(); take(offers[at]); }
  };
  const fuzzy = state.fuzzy && can.text;
  // why something does not work is said under the field
  const refuse = (what) => { close(); input.current.blur(); onRefused(what); };
  const toggleFuzzy = () => { if (!can.text) { refuse('fuzzy'); return; } onRefused(null); fuzzyHabit.set(!fuzzy); set({ fuzzy: !fuzzy }); };
  return (
    <div ref={box} className={s.box} role="search" data-open={open}>
      <div className={s.field} onClick={(e) => { if (e.target === e.currentTarget) input.current.focus(); }}>
        <SearchMark ways={ways} size={17} className={s.lead} />
        {tokens.slice(0, MANY).map((x) => <button key={x.key} type="button" className={s.token} onClick={x.drop} title={t('common.remove')}>{x.mark}<span>{x.name}</span><Icon name="close" size={12} /></button>)}
        {tokens.length > MANY && <span className={`${s.others} num`}>+{tokens.length - MANY}</span>}
        {like && can.image && <span className={s.like}><img src={previewUrl(like.url, 400)} alt={like.name} draggable={false} /><button type="button" onClick={() => set({ like: null })} aria-label={t('search.removeImage')}><Icon name="close" size={10} stroke={2.4} /></button></span>}
        <input ref={input} value={text} placeholder={like ? t('search.withImage') : label} aria-label={label} spellCheck={false} enterKeyHint="search"
          onFocus={() => setOpen(true)} onClick={() => setOpen(true)} onChange={(e) => { setText(e.target.value); setOpen(true); }} onKeyDown={onKey} onPaste={onPaste}
          onCompositionStart={() => setComposing(true)} onCompositionEnd={(e) => { setComposing(false); setText(e.target.value); }} />
        {text && <button type="button" className={s.clear} onClick={() => { setText(''); input.current.focus(); }} aria-label={t('common.clear')}><Icon name="close" size={13} /></button>}
        <Tooltip label={t(can.text ? 'search.fuzzyTip' : 'search.fuzzyNeeds')}><button type="button" className={s.way} aria-label={t('search.fuzzy')} aria-pressed={fuzzy} aria-disabled={!can.text} onClick={toggleFuzzy}><Icon name="fuzzy" size={17} /></button></Tooltip>
        <Tooltip label={t(can.image ? 'search.byImage' : 'search.imageNeeds')}><button type="button" className={s.way} aria-label={t('search.byImage')} aria-disabled={!can.image} onClick={() => (can.image ? onPicture() : refuse('image'))}><Icon name="image-search" size={18} /></button></Tooltip>
      </div>
      {open && (
        <div className={s.panel} data-wide={fields.length > 3}>
          {ways.length > 0 && <SearchLanes ways={ways} className={s.lanes} />}
          {offers.length > 0 && (
            <ul className={s.offers} role="listbox" aria-label={t('multimedia.scopes')}>
              {offers.map((x, i) => (
                <li key={x.id} role="option" aria-selected={i === at} onPointerEnter={() => setAt(i)} onPointerDown={(e) => e.preventDefault()} onClick={() => take(x)}>
                  {x.type === 'platform' ? <PlatformMark platform={x} size={22} /> : <Avatar src={x.avatar} name={x.name} size={24} />}<span>{x.name}</span>
                </li>
              ))}
            </ul>
          )}
          <div className={s.where}>
            <span className={s.fields} role="group" aria-label={t('search.domains')}>
              {fields.map((f) => <button key={f.id} type="button" aria-pressed={state.fields[f.id]} onClick={() => set({ fields: { ...state.fields, [f.id]: !state.fields[f.id] } })}><Icon name={f.icon} size={14} />{f.label}</button>)}
            </span>
            <button ref={platformBtn} type="button" className={s.scope} data-on={inPlatforms.length > 0} aria-expanded={picking === 'platforms'} onClick={() => setPicking((x) => (x === 'platforms' ? null : 'platforms'))}><Icon name="globe" size={14} /><span>{inPlatforms.length ? t('picker.platformsCount', { n: inPlatforms.length }) : t('picker.allPlatforms')}</span><Icon name="chevron-down" size={13} /></button>
            <button ref={authorBtn} type="button" className={s.scope} data-on={byAuthors.length > 0} aria-expanded={picking === 'authors'} onClick={() => setPicking((x) => (x === 'authors' ? null : 'authors'))}><Icon name="user" size={14} /><span>{byAuthors.length ? t('picker.authorsCount', { n: byAuthors.length }) : t('picker.allAuthors')}</span><Icon name="chevron-down" size={13} /></button>
          </div>
        </div>
      )}
      <Popover open={picking === 'platforms'} onClose={() => setPicking(null)} anchor={platformBtn} placement="bottom-start" label={t('picker.platforms')} trapFocus={false}>
        <div data-layer-keep=""><PlatformPicker platforms={platforms} authors={authors} value={inPlatforms} onToggle={(id) => setScope(inPlatforms.includes(id) ? inPlatforms.filter((x) => x !== id) : [...inPlatforms, id], byAuthors)} onClear={() => setScope([], byAuthors)} /></div>
      </Popover>
      <Popover open={picking === 'authors'} onClose={() => setPicking(null)} anchor={authorBtn} placement="bottom-start" label={t('picker.authors')} trapFocus={false}>
        <div data-layer-keep=""><AuthorSelector authors={authors} platforms={platforms} value={byAuthors} onChange={(ids) => setScope(inPlatforms, ids)} autoFocus /></div>
      </Popover>
    </div>
  );
}
