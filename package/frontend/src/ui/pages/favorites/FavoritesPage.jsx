import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { favoriteActions, favoriteKind, sortFavorites, useAuthorList, useFavoriteIds, useFavorites, useFavoritesSearch, useIndexing, usePlatforms } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { cameBack, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { calm } from '../../lib/motion.js';
import { stickTop } from '../../lib/stick.js';
import { isTouch, useNarrow } from '../../lib/useNarrow.js';
import { usePinch } from '../../lib/usePinch.js';
import { moveAmong } from '../../lib/useReorder.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Empty, toast } from '../../components/feedback.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { useKeeping } from '../../features/favorites/useKeeping.js';
import { DropHere } from '../../features/search/DropHere.jsx';
import { MissingModel } from '../../features/search/MissingModel.jsx';
import { isOver } from '../../features/search/SearchProgress.jsx';
import { usePictureIntake } from '../../features/search/usePicture.js';
import { likelyWidth } from '../multimedia/plan.js';
import { ChosenFavorites } from './ChosenFavorites.jsx';
import { SIZES, arrive, isNarrowed, keep, sizeFor } from './plan.js';
import { Pocket } from './Pocket.jsx';
import { Tools } from './Tools.jsx';
import { Wall } from './Wall.jsx';
import s from './FavoritesPage.module.css';

const NONE = new Set();
const SEARCH = 52;               // px of the tools that are scrolled away on a phone: the row with the search field
/** What each way to search has found has a heading of its own, except for what has the words. */
const WAYS = [['words'], ['meaning', 'search.resultsSimilar'], ['scenes', 'search.resultsScenes'], ['picture', 'search.resultsImages']];

/** Posts and files that are kept at hand, in one place: to look at, to search, and to arrange by hand. */
export function FavoritesPage() {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const narrow = useNarrow();
  const { items, view: saved } = useFavorites();
  const kept = useFavoriteIds();
  const { ready } = useIndexing(), can = { text: !!ready.text, image: !!ready.image };
  // the page settings change at once and are saved in the background, as on the home page
  const [own, setOwn] = useState(null), view = own ?? saved;
  const setView = (patch) => { const next = { ...view, ...patch }; setOwn(next); favoriteActions.saveView(next); };
  // what is taken out is gone from here before it is written down
  const all = useMemo(() => sortFavorites(items.filter((x) => kept[x.id]), view.sort, view.order), [items, kept, view.sort, view.order]);

  // ---------------------------------------------------------------- what is looked for
  const [state, setState] = useState(arrive);
  useEffect(() => keep(state), [state]);
  const top = useRef(null), placing = useRef(false);       // another selection is shown: begin at its top
  const set = useCallback((patch) => { placing.current = true; setState((cur) => ({ ...cur, ...patch })); }, []);
  const { text, fields, like, kind, platforms, authors } = state, fuzzy = state.fuzzy && can.text;
  const { question, found } = useFavoritesSearch(text, fields, { fuzzy, picture: can.image ? like?.url ?? null : null });
  const inScope = useMemo(() => (platforms.length + authors.length ? all.filter((x) => platforms.includes(x.platform.id) || authors.includes(x.author.id)) : all), [all, platforms, authors]);
  const hits = useMemo(() => (question ? new Map(found.hits.map((h) => [h.id, h])) : null), [question, found.hits]);
  const matching = useMemo(() => (hits ? inScope.filter((x) => hits.has(x.id)) : inScope), [inScope, hits]);
  const counts = useMemo(() => matching.reduce((n, x) => { const k = favoriteKind(x); n[k] = (n[k] ?? 0) + 1; n.all++; return n; }, { all: 0 }), [matching]);
  const sections = useMemo(() => {
    const shown = kind ? matching.filter((x) => favoriteKind(x) === kind) : matching;
    if (!hits) return [{ way: 'words', items: shown }];
    // those with the words stay in the order of the favorites; what a model has found comes the closest first
    const rank = new Map(found.hits.map((h, i) => [h.id, i]));
    return WAYS.map(([way, heading]) => { const those = shown.filter((x) => hits.get(x.id).way === way); return { way, heading, items: way === 'words' ? those : those.sort((a, b) => rank.get(a.id) - rank.get(b.id)) }; }).filter((x) => x.items.length);
  }, [matching, hits, kind, found.hits]);
  const shown = useMemo(() => sections.flatMap((x) => x.items), [sections]);
  // those there are something of, to narrow it down by
  const { data: allPlatforms = [] } = usePlatforms(), { data: allAuthors = [] } = useAuthorList();
  const scope = useMemo(() => {
    const on = new Set(all.map((x) => x.platform.id)), by = new Set(all.map((x) => x.author.id));
    return { platforms: allPlatforms.filter((p) => on.has(p.id) || platforms.includes(p.id)), authors: allAuthors.filter((a) => by.has(a.id) || authors.includes(a.id)) };
  }, [all, allPlatforms, allAuthors, platforms, authors]);

  const [refused, setRefused] = useState(null);            // 'fuzzy' | 'image': what was asked for and has no model
  const allowed = useCallback(() => setRefused(null), []);
  const intake = usePictureIntake({ allowed: can.image, onPicture: (next) => { setRefused(null); set({ like: next }); }, onRefused: () => setRefused('image'), onBad: () => toast(t('search.notImage'), { tone: 'warn' }) });

  // ---------------------------------------------------------------- the wall
  const [wall, width] = useWidth(), walls = useRef(new Map());
  const size = sizeFor(view.size, width);
  const pinch = usePinch((d) => { const next = Math.min(SIZES, Math.max(1, size + d)); if (next !== size) setView({ size: next }); }, '[data-favorite]');
  const [art, artHeight] = useHeight(460), [tools, toolsHeight] = useHeight(57);
  useLayoutEffect(() => {
    if (!placing.current) return;
    placing.current = false;
    const y = top.current.getBoundingClientRect().top + window.scrollY - stickTop() + (narrow ? SEARCH : 0);
    if (window.scrollY > y) window.scrollTo({ top: y });
  }, [state]); // eslint-disable-line react-hooks/exhaustive-deps
  const [settled, setSettled] = useState(false);           // the first ones come one after the other, all others are there at once
  useEffect(() => { const timer = setTimeout(() => setSettled(true), 1200); return () => clearTimeout(timer); }, []);
  const covered = () => stickTop() + (narrow ? toolsHeight - SEARCH : toolsHeight);

  // ---------------------------------------------------------------- choosing, taking out, arranging, opening
  const [picked, setPicked] = useState(NONE), [choosing, setChoosing] = useState(false), selecting = choosing || picked.size > 0;
  const setMany = useCallback((ids, to) => setPicked((cur) => { const next = new Set(cur); for (const id of ids) (to ? next.add(id) : next.delete(id)); return next; }), []);
  const stopSelecting = useCallback(() => { setPicked(NONE); setChoosing(false); }, []);
  const pick = useRowPicking({ order: shown.map((x) => x.id), isOn: (id) => picked.has(id), set: setMany });
  useEscape(selecting, stopSelecting);
  useEffect(() => { if ([...picked].some((id) => !kept[id])) setPicked((cur) => new Set([...cur].filter((id) => kept[id]))); }, [picked, kept]);
  const keeping = useKeeping();
  const now = useRef(null);
  now.current = {
    all, shown, picked, keeping,
    arrange: (order) => { if (view.sort !== 'custom') toast(t('home.customOrder'), { icon: 'sort' }); setView({ sort: 'custom', order }); },
    words: { front: t('favorites.toFront'), end: t('favorites.toEnd'), select: t('multimedia.select') },
  };
  const on = useMemo(() => {
    const ids = () => now.current.all.map((x) => x.id);
    const take = (some) => { for (const id of some) fade(wall.current.querySelector(`[data-favorite="${CSS.escape(id)}"]`)); now.current.keeping(some, false); };
    const reveal = (id) => { for (const w of walls.current.values()) if (w?.reveal(id)) return; };
    /** The lightbox goes through all that is shown here; what only looks out of the pocket, through all favorites. */
    const view = (id) => {
      const media = (list) => list.filter((x) => x.type === 'file' && x.kind), here = media(now.current.shown), list = here.some((x) => x.id === id) ? here : media(now.current.all);
      open('lightbox', { ids: list.map((x) => x.id), starts: list.flatMap((x, i) => (x.post.id === list[i - 1]?.post.id ? [] : [i])), at: list.findIndex((x) => x.id === id), onMove: reveal });
    };
    const subject = (x) => {
      const { picked: chosen, all: every, words, arrange } = now.current, { id, type, post, author } = x;
      if (chosen.size > 1 && chosen.has(id)) return { type: 'several', ids: [...chosen], files: true, looks: every.filter((y) => chosen.has(y.id)).map((y) => (y.type === 'post' ? y.cover?.url : y.preview)).filter(Boolean), take };
      const others = ids().filter((y) => y !== id);
      const also = [[{ icon: 'to-front', label: words.front, onClick: () => arrange([id, ...others]) }, { icon: 'to-end', label: words.end, onClick: () => arrange([...others, id]) }], [{ icon: 'select', label: words.select, onClick: () => setMany([id], true) }]];
      return type === 'post' ? { type, post: { id, title: x.title, cover: x.cover?.url ?? null, publishedAt: x.publishedAt }, author, take, also } : { type, file: x, post, author, take, also, view: x.kind ? view : undefined };
    };
    return { take, view, subject, pick, pickMore: (id) => setMany([id], true), move: (id, among, index) => now.current.arrange(moveAmong(ids(), among, id, index)) };
  }, [open, pick, setMany, wall]);

  usePageMeta({ page: 'favorites', scope: 'home', overArt: true, artHeight });
  const [quiet] = useState(cameBack);                      // back from a post everything is simply there again
  const searching = !!question || found.ways.length > 0, looking = !found.done, narrowed = isNarrowed(state);
  const clear = () => set({ text: '', like: null, kind: null, platforms: [], authors: [] });
  return (
    <div className={s.page} style={{ '--tools-h': `${toolsHeight}px` }} data-quiet={quiet} data-settled={settled} {...intake.dropping} {...about(() => ({ type: 'page', also: all.length ? [[{ icon: 'select', label: t('multimedia.select'), onClick: () => setChoosing(true) }]] : [] }))}>
      <Pocket ref={art} items={all} on={on} />
      <div ref={top} />
      {(all.length > 0 || narrowed) && (
        <Tools ref={tools} state={state} set={set} setScope={(p, a) => set({ platforms: p, authors: a })} counts={counts} scope={scope} view={view} setView={setView} size={size} ways={found.ways} can={can}
          onRefused={setRefused} onPicture={intake.choose} onPaste={intake.paste} selecting={selecting} onSelect={() => (selecting ? stopSelecting() : setChoosing(true))} />
      )}
      <div ref={scrollsUnlessHeld} className={s.body}>
        {refused && <MissingModel what={refused} className={s.missing} onArrived={allowed} onClose={() => setRefused(null)} />}
        {narrowed && (shown.length > 0 || looking) && (
          <div className={s.sum}>
            <span className="num" role="status">
              {t(looking && searching ? 'search.soFar' : 'search.results', { n: fmt.number(shown.length) })}
              {found.ways.some((w) => w.id === 'meaning' && !isOver(w)) && <i>{t('search.moreSimilar')}</i>}
            </span>
            <button type="button" onClick={clear}><Icon name="undo" size={14} />{t('multimedia.clear')}</button>
          </div>
        )}
        <div ref={pinch} className={s.hung}><div ref={wall}>
          {sections.map(({ way, heading, items: those }) => (
            <section key={way} aria-label={heading && t(heading)}>
              {heading && <h2 className={s.heading}>{t(heading)}<span className="num">{t('search.results', { n: fmt.number(those.length) })}</span></h2>}
              {/* what a model has put in order is not arranged by hand */}
              <Wall ref={(w) => { walls.current.set(way, w); }} items={those} width={width} size={size} titled={view.titles} hits={hits} picked={picked} selecting={selecting} movable={way === 'words'} covered={covered} on={on} />
            </section>
          ))}
        </div></div>
        {!all.length && !narrowed ? <Nothing /> : !shown.length && !looking && (
          <Empty title={t(like && !found.searched ? 'search.noneIndexed' : 'multimedia.noneTitle')} action={<Button icon="undo" onClick={clear}>{t('multimedia.clear')}</Button>}>{!like && t('multimedia.noneBody')}</Empty>
        )}
      </div>
      <ChosenFavorites picked={picked} items={all} shown={shown} onAll={() => setPicked(new Set(shown.map((x) => x.id)))} onTake={(ids) => { stopSelecting(); on.take(ids); }} onDone={stopSelecting} />
      <DropHere over={intake.over} allowed={can.image} />
    </div>
  );
}

/** How to get something in here, for as long as there is nothing. */
function Nothing() {
  const t = useT();
  const touch = isTouch(), how = touch ? ['star', 'select'] : ['star', 'select', 'menu'];
  return (
    <div className={s.nothing}>
      <h2>{t('favorites.emptyTitle')}</h2>
      <ul style={{ '--ways': how.length }}>{how.map((k) => <li key={k}>{k === 'menu' ? <Mouse /> : <Icon name={k} size={30} stroke={1.4} />}<b>{t(`favorites.how.${k}.title`)}</b><span>{t(`favorites.how.${k}.${touch ? 'touch' : 'body'}`)}</span></li>)}</ul>
      <Button variant="primary" icon="multimedia" onClick={() => navigate(paths.multimedia(), { to: 'top' })}>{t('favorites.look')}</Button>
    </div>
  );
}
/** A mouse, with its right button lit. */
const Mouse = () => <svg width="30" height="30" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M12.6 3.2a5.4 5.4 0 0 1 4.8 5.4v1.8h-4.8Z" fill="var(--star)" stroke="none" /><rect x="6.4" y="3.2" width="11.2" height="17.6" rx="5.6" /><path d="M6.4 10.4h11.2M12 3.2v7.2" /></svg>;

/** Something is taken out: a likeness of it fades where it was, while the others close the gap. */
function fade(el) {
  if (!el || calm()) return;
  const r = el.getBoundingClientRect(), ghost = el.cloneNode(true);
  if (r.bottom < 0 || r.top > innerHeight) return;
  for (const name of ['data-favorite', 'data-pick', 'data-reorder-id', 'data-asked']) ghost.removeAttribute(name);
  ghost.querySelector('[data-media]')?.removeAttribute('data-media');
  Object.assign(ghost.style, { position: 'fixed', left: `${r.left}px`, top: `${r.top}px`, translate: 'none', animation: 'none', pointerEvents: 'none' });
  el.closest('main').append(ghost);
  ghost.animate([{ opacity: 1 }, { opacity: 0, transform: 'scale(0.9)' }], { duration: 260, easing: 'ease-out', fill: 'forwards' }).finished.finally(() => ghost.remove());
}

/** → [ref, width] of an element, kept up to date. */
function useWidth() {
  const ref = useRef(null);
  const [width, setWidth] = useState(likelyWidth);
  useLayoutEffect(() => {
    const measure = () => setWidth(Math.floor(ref.current.clientWidth));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}
/** → [ref, height] of an element, which need not be there all the time. */
function useHeight(first) {
  const [height, setHeight] = useState(first);
  const ref = useCallback((el) => {
    if (!el) return undefined;
    const ro = new ResizeObserver(() => setHeight(el.offsetHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, height];
}
