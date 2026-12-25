import { useEffect, useMemo, useRef, useState } from 'react';
import { useAuthorList, useImageSearch, useIndexing, usePlatforms, useSearch } from '../../../bridge/index.js';
import { navigate, paths } from '../../../app/router.jsx';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { FILE_ICON } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Checkbox } from '../../components/controls.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { Popover, Portal, Tooltip, usePresence, useScrollLock } from '../../components/overlay.jsx';
import { Spinner, toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { usePicture } from './usePicture.js';
import s from './SearchPalette.module.css';

const MAX_TOKENS = 8;
const FEW_IMAGES = 8;          // two rows, when there are results for words under them
const FIELDS = [['title', 'text'], ['body', 'file'], ['image', 'image'], ['files', 'archive']];
/** Whether fuzzy search is on is a habit, not part of one search: it is kept between openings. */
const habit = {
  get: () => { try { return localStorage.getItem('postpock.ui.fuzzy') === '1'; } catch { return false; } },
  set: (on) => { try { localStorage.setItem('postpock.ui.fuzzy', on ? '1' : '0'); } catch { /* for this visit only */ } },
};

function Marked({ text, ranges }) {
  if (!ranges?.length) return text;
  const out = [];
  let at = 0;
  ranges.forEach(([a, b], i) => { out.push(text.slice(at, a), <mark key={i}>{text.slice(a, b)}</mark>); at = b; });
  out.push(text.slice(at));
  return out;
}

const NO_IMAGES = [];
const CAN_DROP = !matchMedia('(hover: none) and (pointer: coarse)').matches;      // not on a phone
const initialDomains = (authorId) => (authorId
  ? { platforms: [], authors: [authorId], title: false, body: false, image: false, files: false }
  : { platforms: [], authors: [], title: true, body: true, image: false, files: false });

export default function SearchPalette({ open, onClose, authorId, nonce }) {
  const t = useT();
  const fmt = useFormat();
  const { mounted, state } = usePresence(open, 220);
  const [text, setText] = useState('');
  const [domains, setDomains] = useState(() => initialDomains(authorId));
  const [active, setActive] = useState(0);
  const [pickAuthors, setPickAuthors] = useState(false);
  const [pickPlatforms, setPickPlatforms] = useState(false);
  const platformBtn = useRef(null);
  const input = useRef(null);
  const authorChip = useRef(null);
  const list = useRef(null);
  const { open: openOverlay } = useOverlays();
  const { data: platforms } = usePlatforms();
  const { data: authors } = useAuthorList();
  const { ready, models, unindexed } = useIndexing();
  const [wantsFuzzy, setWantsFuzzy] = useState(habit.get);
  const [refused, setRefused] = useState(null);              // 'fuzzy' | 'image': what was asked for and has no model
  // both ways need a model that works at this moment; without it they are off, whatever was chosen before
  const fuzzy = wantsFuzzy && !!ready.text;
  const { picture, over, ...bring } = usePicture({
    allowed: !!ready.image,
    onBrought: () => { setRefused(null); input.current?.focus(); },
    onRefused: () => setRefused('image'),
    onBad: () => toast(t('search.notImage'), { tone: 'warn' }),
  });
  const url = picture?.url ?? null;
  const { data, loading, settledText } = useSearch(text, domains, { fuzzy });
  const { data: alike, loading: comparing } = useImageSearch(url, domains);
  useScrollLock(mounted);

  // every opening starts from its page's scope
  useEffect(() => { if (open) { setDomains(initialDomains(authorId)); setText(''); setActive(0); bring.clear(); setRefused(null); setTimeout(() => input.current?.focus(), 30); } }, [open, nonce, authorId]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { setActive(0); }, [settledText, domains, url, fuzzy]);
  // what was missing has arrived
  useEffect(() => { if (refused && ready[refused === 'fuzzy' ? 'text' : 'image']) setRefused(null); }, [refused, ready]);

  const toggleFuzzy = () => {
    if (!ready.text) { setRefused('fuzzy'); return; }
    setWantsFuzzy(!fuzzy); habit.set(!fuzzy); setRefused(null);
  };

  const [allImages, setAllImages] = useState(false);
  useEffect(() => setAllImages(false), [url]);
  const found = (url && alike?.images) || NO_IMAGES;
  const similar = useMemo(() => (settledText && !allImages ? found.slice(0, FEW_IMAGES) : found), [found, settledText, allImages]);
  const items = useMemo(() => [
    ...similar.map((x) => ({ kind: 'image', id: x.id, go: () => navigate(paths.post(x.post.id)) })),
    ...data.authors.map((a) => ({ kind: 'author', id: a.id, go: () => navigate(paths.author(a.id)) })),
    ...data.posts.map((p) => ({ kind: 'post', id: p.post.id, go: () => navigate(paths.post(p.post.id)) })),
  ], [data, similar]);
  const choose = (item) => { if (!item) return; onClose(); item.go(); };
  const onKey = (e) => {
    const typing = e.target === input.current;             // on a button these keys are the button's
    if (e.key === 'Escape') { e.preventDefault(); onClose(); }
    else if (e.key === 'Backspace' && typing && url && !text) { e.preventDefault(); bring.clear(); }
    else if (e.key === 'ArrowDown') { e.preventDefault(); setActive((a) => Math.min(items.length - 1, a + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setActive((a) => Math.max(0, a - 1)); }
    else if (e.key === 'Enter' && typing && !e.nativeEvent.isComposing) { e.preventDefault(); choose(items[active]); }
  };
  useEffect(() => { list.current?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' }); }, [active]);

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
  let k = -1;
  // a model of the kind that is missing may be on its way already
  const arriving = refused && models.find((m) => m.kind === (refused === 'fuzzy' ? 'text' : 'image') && m.state === 'downloading');
  const goIndex = (props) => { onClose(); openOverlay('index', props); };
  const busy = loading || (url && comparing && !alike);
  const nothing = !busy && !items.length && (settledText || url);

  return (
    <Portal>
      <div className={s.layer} data-state={state} {...bring.dropping}>
        <div className={s.scrim} onPointerDown={onClose} />
        <div className={s.palette} role="dialog" aria-modal="true" aria-label={t('bar.search')} onKeyDown={onKey}>
          <div className={s.inputRow}>
            {busy ? <Spinner size={20} className={s.lead} /> : <Icon name="search" size={21} className={s.lead} />}
            {picture && (
              <span className={s.picture}>
                <img src={url} alt={picture.name} draggable={false} />
                <button type="button" onClick={() => { bring.clear(); input.current?.focus(); }} aria-label={t('search.removeImage')}><Icon name="close" size={11} stroke={2.4} /></button>
              </span>
            )}
            <input ref={input} className={s.input} value={text} onChange={(e) => setText(e.target.value)} onPaste={bring.paste} placeholder={t(url ? 'search.withImage' : 'search.placeholder')} spellCheck={false} />
            <Tooltip label={t(ready.text ? 'search.fuzzyTip' : 'search.fuzzyNeeds')}>
              <button type="button" className={s.way} aria-pressed={fuzzy} aria-disabled={!ready.text} onClick={toggleFuzzy}><Icon name="fuzzy" size={17} /><span>{t('search.fuzzy')}</span></button>
            </Tooltip>
            <Tooltip label={t(ready.image ? 'search.byImage' : 'search.imageNeeds')}>
              <button type="button" className={`${s.way} ${s.wayIcon}`} aria-label={t('search.byImage')} aria-disabled={!ready.image} onClick={bring.choose}><Icon name="image-search" size={19} /></button>
            </Tooltip>
            <kbd className={s.esc} onClick={onClose}>Esc</kbd>
          </div>
          {refused && (
            <p className={s.refused} role="alert">
              <Icon name="alert" size={16} />
              <span>{t(refused === 'fuzzy' ? 'search.fuzzyNeeds' : 'search.imageNeeds')}{arriving && ` ${t('search.onItsWay', { name: arriving.name })}`}</span>
              <button type="button" className={s.refusedGo} onClick={() => goIndex({ part: 'models' })}>{t('indexing.chooseModel')}</button>
              <button type="button" className={s.refusedClose} onClick={() => { setRefused(null); input.current?.focus(); }} aria-label={t('common.close')}><Icon name="close" size={14} /></button>
            </p>
          )}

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
              {(domains.platforms.length > 0 || domains.authors.length > 0) && (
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

          <div ref={list} className={s.results}>
            {!settledText && !url && <div className={s.hint}><Icon name="sparkle" size={18} />{t(ready.image && CAN_DROP ? 'search.idleImage' : 'search.idle')}</div>}
            {nothing && (
              <div className={s.hint}>
                <Icon name="search" size={18} />
                {t(settledText ? 'search.none' : alike?.searched ? 'search.noneImage' : 'search.noneIndexed')}
                {!settledText && !alike?.searched && <button type="button" onClick={() => goIndex({ pick: true, authorId: domains.authors.length === 1 ? domains.authors[0] : undefined })}>{t('search.goIndex')}</button>}
              </div>
            )}
            {similar.length > 0 && (
              <section>
                <h4 className={s.section}>
                  {t('search.resultsImages')}
                  {similar.length < found.length && <button type="button" className={s.showAll} onClick={() => setAllImages(true)}>{t('search.allImages', { n: found.length })}</button>}
                </h4>
                <div className={s.images}>
                  {similar.map((x) => {
                    const idx = ++k;
                    return (
                      <button key={x.id} type="button" className={s.imageHit} style={{ '--i': Math.min(idx, 14) }} data-active={idx === active} onPointerEnter={() => setActive(idx)} onClick={() => choose(items[idx])}>
                        <Picture src={x.url} alt={x.name} className={s.imagePic} />
                        <span className={s.imageTitle}>{x.post.title}</span>
                        <span className={s.imageAuthor}><Avatar src={x.author.avatar} name={x.author.name} size={14} />{x.author.name}</span>
                      </button>
                    );
                  })}
                </div>
              </section>
            )}
            {data.authors.length > 0 && (
              <section>
                <h4 className={s.section}>{t('search.resultsAuthors')}</h4>
                <div className={s.authors}>
                  {data.authors.map((a) => {
                    const idx = ++k;
                    return (
                      <button key={a.id} type="button" className={s.authorHit} data-active={idx === active} onPointerEnter={() => setActive(idx)} onClick={() => choose(items[idx])}>
                        <Avatar src={a.avatar} name={a.name} size={34} />
                        <span className={s.authorName}>{a.name}</span>
                        <span className={s.authorMeta}>{t('home.posts', { n: a.postCount })}</span>
                      </button>
                    );
                  })}
                </div>
              </section>
            )}
            {data.posts.length > 0 && (
              <section>
                <h4 className={s.section}>{t('search.resultsPosts')}<span className={s.count}>{t('search.results', { n: data.total })}</span></h4>
                <ul>
                  {data.posts.map((h) => {
                    const idx = ++k;
                    return (
                      <li key={h.post.id}>
                        <button type="button" className={s.hit} data-active={idx === active} onPointerEnter={() => setActive(idx)} onClick={() => choose(items[idx])}>
                          <Picture src={h.post.cover?.url} className={s.hitCover} />
                          <span className={s.hitBody}>
                            <span className={s.hitTitle}><Marked text={h.post.title} ranges={h.titleRanges} /></span>
                            {h.snippet && <span className={s.snippet}><Marked text={h.snippet.text} ranges={h.snippet.ranges} /></span>}
                            {h.image && <span className={s.snippet}><Icon name="image" size={13} /> {h.image}</span>}
                            {h.files?.slice(0, 2).map((f) => (
                              <span key={f.id} className={s.fileHit}>
                                <Icon name={FILE_ICON[f.kind] ?? 'file'} size={13} /><b><Marked text={f.name} ranges={f.ranges} /></b>
                                {f.snippet && <span><Marked text={f.snippet.text} ranges={f.snippet.ranges} /></span>}
                              </span>
                            ))}
                            <span className={s.hitMeta}>
                              <Avatar src={h.author.avatar} name={h.author.name} size={16} />{h.author.name}
                              <span className={s.dot}>·</span>{fmt.dateSmart(h.post.publishedAt)}
                              {h.matched.map((m) => <span key={m} className={s.badge}>{t(`search.matched.${m}`)}</span>)}
                              {h.similar && <span className={s.badge} data-similar=""><Icon name="fuzzy" size={11} />{t('search.similar')}</span>}
                            </span>
                          </span>
                          <Icon name="arrow-right" size={16} className={s.go} />
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>
            )}
            {fuzzy && settledText && !loading && unindexed > 0 && (
              <p className={s.left}><span className="num">{t('search.notIndexed', { n: fmt.number(unindexed) })}</span><button type="button" onClick={() => goIndex({ filter: 'none', pick: true })}>{t('search.goIndex')}</button></p>
            )}
          </div>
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

/** A searchable list of every platform; picking several searches their union. */
function PlatformPicker({ platforms, authors, value, onToggle, onClear }) {
  const t = useT();
  const [q, setQ] = useState('');
  const shown = platforms.filter((p) => !q || p.name.toLowerCase().includes(q.toLowerCase()));
  const count = (id) => authors.filter((a) => a.platformId === id).length;
  return (
    <div className={s.picker}>
      <div className={s.pickerSearch}>
        <Icon name="search" size={15} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('home.findPlatform')} autoFocus />
      </div>
      <ul className={s.pickerList}>
        {shown.map((p) => (
          <li key={p.id}>
            <Checkbox className={s.pickerRow} checked={value.includes(p.id)} onChange={() => onToggle(p.id)} label={
              <span className={s.pickerItem}>
                <PlatformMark platform={p} size={20} />
                <span className={s.pickerName}>{p.name}</span>
                <span className={`${s.pickerPlat} num`}>{count(p.id)}</span>
              </span>
            } />
          </li>
        ))}
      </ul>
      <div className={s.pickerFoot}>
        <span>{value.length ? t('picker.platformsCount', { n: value.length }) : t('picker.allPlatforms')}</span>
        {value.length > 0 && <button type="button" onClick={onClear}>{t('common.clear')}</button>}
      </div>
    </div>
  );
}
