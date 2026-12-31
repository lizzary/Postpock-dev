import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useAuthorList, useIndexing, usePlatforms, useSearch } from '../../../bridge/index.js';
import { navigate, paths } from '../../../app/router.jsx';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { fuzzyHabit } from '../../lib/habit.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { PlatformPicker } from '../../components/PlatformPicker.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { Popover, Portal, Tooltip, useEscape, usePresence, useScrollLock } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { showPlatform } from '../../pages/home/Library.jsx';
import { showInPost } from '../lightbox/showInPost.js';
import { MissingModel } from './MissingModel.jsx';
import { SearchLanes, SearchMark } from './SearchProgress.jsx';
import { SearchResults, notesOf } from './SearchResults.jsx';
import { usePicture } from './usePicture.js';
import s from './SearchPalette.module.css';

const MAX_TOKENS = 8;
const FEW = { picture: 8, scenes: 4 };          // pictures that are shown at first, when there are results for words under them: two rows, and one
const FIELDS = [['title', 'text'], ['body', 'file'], ['image', 'image'], ['files', 'archive'], ['notes', 'note']];

const CAN_DROP = !matchMedia('(hover: none) and (pointer: coarse)').matches;      // not on a phone
const initialDomains = (authorId) => (authorId
  ? { platforms: [], authors: [authorId], title: false, body: false, image: false, files: false, notes: false }
  : { platforms: [], authors: [], title: true, body: true, image: false, files: false, notes: true });

/** authorId: only look there at first · text: what is looked for at first */
export default function SearchPalette({ open, onClose, authorId, text: given = '', nonce }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useSmall();
  const { mounted, state } = usePresence(open, 220);
  const [text, setText] = useState('');
  const [domains, setDomains] = useState(() => initialDomains(authorId));
  const [pickAuthors, setPickAuthors] = useState(false);
  const [pickPlatforms, setPickPlatforms] = useState(false);
  const platformBtn = useRef(null);
  const input = useRef(null);
  const authorChip = useRef(null);
  const results = useRef(null);
  const { open: openOverlay } = useOverlays();
  const { data: platforms } = usePlatforms();
  const { data: authors } = useAuthorList();
  const { ready, unindexed } = useIndexing();
  const [wantsFuzzy, setWantsFuzzy] = useState(fuzzyHabit.get);
  const [refused, setRefused] = useState(null);              // 'fuzzy' | 'image': what was asked for and has no model
  const allowed = useCallback(() => setRefused(null), []);
  // both ways need a model that works at this moment; without it they are off, whatever was chosen before
  const fuzzy = wantsFuzzy && !!ready.text;
  const { picture, over, ...bring } = usePicture({
    allowed: open && !!ready.image,
    onBrought: () => { setRefused(null); input.current?.focus(); },
    onRefused: () => setRefused('image'),
    onBad: () => toast(t('search.notImage'), { tone: 'warn' }),
  });
  const url = picture?.url ?? null;
  const { question, text: words, found } = useSearch(text, domains, { fuzzy, picture: url, open, authors });
  useScrollLock(mounted);
  useEscape(open, onClose);

  // every opening starts from its page's scope
  useEffect(() => {
    bring.clear();
    setText(open ? given : '');
    if (!open) return;
    setDomains(initialDomains(authorId));
    setRefused(null);
    const timer = setTimeout(() => input.current?.focus(), 30);
    return () => clearTimeout(timer);
  }, [open, nonce, authorId]); // eslint-disable-line react-hooks/exhaustive-deps

  const toggleFuzzy = () => {
    if (!ready.text) { setRefused('fuzzy'); return; }
    setWantsFuzzy(!fuzzy); fuzzyHabit.set(!fuzzy); setRefused(null);
  };

  const [whole, setWhole] = useState({});                    // the ways whose pictures are all shown, not just the first few
  useEffect(() => setWhole({}), [url, words]);
  const pictures = useMemo(() => {
    const some = (way, list) => (words && !whole[way] ? list.slice(0, FEW[way]) : list);
    return { picture: some('picture', found.images), scenes: some('scenes', found.scenes) };
  }, [found.images, found.scenes, words, whole]);
  const items = useMemo(() => [
    // a video leads to the moment that was found
    ...Object.entries(pictures).flatMap(([way, list]) => list.map((x) => ({ key: `${way}:${x.id}`, ...(x.kind === 'video' ? { show: () => showInPost(x.post.id, x.id, x) } : { to: paths.post(x.post.id) }) }))),
    ...found.platforms.map((p) => ({ key: `platform:${p.id}`, show: () => showPlatform(p.id) })),
    ...found.authors.map((a) => ({ key: `author:${a.id}`, to: paths.author(a.id) })),
    ...found.posts.flatMap((h) => [{ key: `post:${h.post.id}`, to: paths.post(h.post.id) },
      ...notesOf(h).map((n, i) => ({ key: `note:${h.post.id}:${i}`, show: () => showInPost(h.post.id, n.fileId, { moment: n.moment, noted: true }) }))]),
  ], [found, pictures]);
  // the first result is the one that Enter opens, until another is pointed at. It stays the same one while more are coming in
  const [pin, setPin] = useState({ question: null, key: null });
  if (pin.question !== question || (pin.key == null && items.length)) setPin({ question, key: items[0]?.key ?? null });
  const at = Math.max(0, items.findIndex((x) => x.key === pin.key)), active = items[at]?.key;
  const point = (key) => setPin({ question, key });
  const choose = (key) => { const item = items.find((x) => x.key === key); if (item) { onClose(); if (item.show) item.show(); else navigate(item.to); } };
  const onKey = (e) => {
    const typing = e.target === input.current;             // on a button these keys are the button's
    if (e.key === 'Backspace' && typing && url && !text) { e.preventDefault(); bring.clear(); }
    else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && items.length) {
      e.preventDefault();
      const { key } = items[Math.min(items.length - 1, Math.max(0, at + (e.key === 'ArrowDown' ? 1 : -1)))];
      point(key);
      results.current.reveal(key);
    }
    else if (e.key === 'Enter' && typing && !e.nativeEvent.isComposing) { e.preventDefault(); choose(active); }
  };

  if (!mounted) return null;
  const toggle = (k) => setDomains((d) => ({ ...d, [k]: !d[k] }));
  const togglePlatform = (id) => setDomains((d) => ({ ...d, platforms: d.platforms.includes(id) ? d.platforms.filter((x) => x !== id) : [...d.platforms, id] }));
  const toggleAuthor = (id) => setDomains((d) => ({ ...d, authors: d.authors.includes(id) ? d.authors.filter((x) => x !== id) : [...d.authors, id] }));
  const tokens = [
    ...(platforms ?? []).filter((p) => domains.platforms.includes(p.id))
      .map((p) => ({ key: `p:${p.id}`, name: p.name, mark: <PlatformMark platform={p} size={16} />, remove: () => togglePlatform(p.id) })),
    ...(authors ?? []).filter((a) => domains.authors.includes(a.id))
      .map((a) => ({ key: `a:${a.id}`, name: a.name, mark: <Avatar src={a.avatar} name={a.name} size={18} />, remove: () => toggleAuthor(a.id) })),
  ];
  const goIndex = (props) => { onClose(); openOverlay('index', props); };
  // the ways to search other than by the letters
  const others = (
    <>
      <Tooltip label={t(ready.text ? 'search.fuzzyTip' : 'search.fuzzyNeeds')}>
        <button type="button" className={s.way} aria-label={t('search.fuzzy')} aria-pressed={fuzzy} aria-disabled={!ready.text} onClick={toggleFuzzy}><Icon name="fuzzy" size={17} /><span>{t('search.fuzzy')}</span></button>
      </Tooltip>
      <Tooltip label={t(ready.image ? 'search.byImage' : 'search.imageNeeds')}>
        <button type="button" className={`${s.way} ${s.wayIcon}`} aria-label={t('search.byImage')} aria-disabled={!ready.image} onClick={bring.choose}><Icon name="image-search" size={19} /></button>
      </Tooltip>
    </>
  );
  const nothing = question && found.done && !items.length, failed = found.ways.some((w) => w.state === 'failed');

  return (
    <Portal>
      <div className={s.layer} data-state={state} {...bring.dropping}>
        <div className={s.scrim} onPointerDown={onClose} />
        <div className={s.palette} role="dialog" aria-modal="true" aria-label={t('bar.search')} onKeyDown={onKey}>
          <div className={s.inputRow}>
            <SearchMark ways={found.ways} className={s.lead} />
            {picture && (
              <span className={s.picture}>
                <img src={url} alt={picture.name} draggable={false} />
                <button type="button" onClick={() => { bring.clear(); input.current?.focus(); }} aria-label={t('search.removeImage')}><Icon name="close" size={11} stroke={2.4} /></button>
              </span>
            )}
            <input ref={input} className={s.input} value={text} onChange={(e) => setText(e.target.value)} onPaste={bring.paste} placeholder={t(url ? 'search.withImage' : 'search.placeholder')} spellCheck={false} enterKeyHint="go" />
            {!narrow && others}
            {narrow ? <IconButton icon="close" label={t('common.close')} onClick={onClose} /> : <kbd className={s.esc} onClick={onClose}>Esc</kbd>}
          </div>
          {refused && <MissingModel what={refused} className={s.refused} onArrived={allowed} onClose={() => { setRefused(null); input.current?.focus(); }} onLeave={onClose} />}

          <div className={s.domains}>
            <div className={s.domainRow}>
              <span className={s.fields} role="group" aria-label={t('search.domains')}>
                {FIELDS.map(([k, icon]) => (
                  <button key={k} type="button" className={s.field} aria-pressed={domains[k]} onClick={() => toggle(k)}>
                    <Icon name={icon} size={14} />{t(`search.${k}`)}
                  </button>
                ))}
              </span>
              <span className={s.sep} />
              <button ref={platformBtn} type="button" className={s.scopeBtn} data-on={domains.platforms.length > 0} aria-expanded={pickPlatforms} onClick={() => setPickPlatforms((v) => !v)}>
                <Icon name="globe" size={14} />
                <span>{domains.platforms.length ? t('picker.platformsCount', { n: domains.platforms.length }) : t('picker.allPlatforms')}</span>
                <Icon name="chevron-down" size={13} />
              </button>
              <button ref={authorChip} type="button" className={s.scopeBtn} data-on={domains.authors.length > 0} aria-expanded={pickAuthors} onClick={() => setPickAuthors((v) => !v)}>
                <Icon name="user" size={14} />
                <span>{domains.authors.length ? t('picker.authorsCount', { n: domains.authors.length }) : t('picker.allAuthors')}</span>
                <Icon name="chevron-down" size={13} />
              </button>
              {narrow && others}
              {!narrow && (domains.platforms.length > 0 || domains.authors.length > 0) && (
                <button type="button" className={s.reset} onClick={() => setDomains((d) => ({ ...d, platforms: [], authors: [] }))}>{t('common.clear')}</button>
              )}
            </div>
            {tokens.length > 0 && (
              <div className={s.picked}>
                {tokens.slice(0, MAX_TOKENS).map((x) => (
                  <button key={x.key} type="button" className={s.pickedAuthor} onClick={x.remove}>
                    {x.mark}{x.name}<Icon name="close" size={12} />
                  </button>
                ))}
                {tokens.length > MAX_TOKENS && <span className={s.pickedMore}>+{tokens.length - MAX_TOKENS}</span>}
              </div>
            )}
          </div>

          <SearchLanes ways={found.ways} className={s.lanes} onGo={(way) => results.current.goTo(way)} />
          <p className="sr-only" role="status">{question ? t(found.done ? 'search.results' : 'search.soFar', { n: found.total + found.similar + found.authors.length + found.scenes.length + found.images.length }) : ''}</p>

          <SearchResults ref={results} found={found} question={question} words={words} pictures={pictures} active={active} onPoint={point} onChoose={choose} onAll={(way) => setWhole((cur) => ({ ...cur, [way]: true }))} onLeave={onClose}>
            {!question && !found.ways.length && <div className={s.hint}><Icon name="sparkle" size={18} />{t(ready.image && CAN_DROP ? 'search.idleImage' : 'search.idle')}</div>}
            {nothing && (
              <div className={s.hint}>
                <Icon name="search" size={18} />
                {t(failed ? 'search.failed' : words ? 'search.none' : found.searched ? 'search.noneImage' : 'search.noneIndexed')}
                {!failed && !words && !found.searched && <button type="button" onClick={() => goIndex({ pick: true, authorId: domains.authors.length === 1 ? domains.authors[0] : undefined })}>{t('search.goIndex')}</button>}
              </div>
            )}
            {fuzzy && words && found.done && unindexed > 0 && (
              <p className={s.left}><span className="num">{t('search.notIndexed', { n: fmt.number(unindexed) })}</span><button type="button" onClick={() => goIndex({ filter: 'none', pick: true })}>{t('search.goIndex')}</button></p>
            )}
          </SearchResults>
          {over && (
            <div className={s.drop} data-refused={!ready.image}>
              <Icon name={ready.image ? 'image-search' : 'alert'} size={26} />{t(ready.image ? 'search.drop' : 'search.imageNeeds')}
            </div>
          )}
        </div>

        <Popover open={pickAuthors} onClose={() => setPickAuthors(false)} anchor={authorChip} placement="bottom-start" label={t('search.chooseAuthors')} trapFocus={false}>
          <AuthorSelector authors={authors ?? []} platforms={platforms ?? []} value={domains.authors} onChange={(ids) => setDomains((d) => ({ ...d, authors: ids }))} autoFocus />
        </Popover>
        <Popover open={pickPlatforms} onClose={() => setPickPlatforms(false)} anchor={platformBtn} placement="bottom-start" label={t('picker.platforms')} trapFocus={false}>
          <PlatformPicker platforms={platforms ?? []} authors={authors ?? []} value={domains.platforms} onToggle={togglePlatform}
            onClear={() => setDomains((d) => ({ ...d, platforms: [] }))} />
        </Popover>
      </div>
    </Portal>
  );
}
