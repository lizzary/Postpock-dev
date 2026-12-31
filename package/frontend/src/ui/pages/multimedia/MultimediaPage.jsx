import { useCallback, useEffect, useLayoutEffect, useMemo, useOptimistic, useRef, useState, useTransition } from 'react';
import { mediaActions, preloadMultimedia, useAuthorList, useMultimedia, useIndexing, useMediaItems, usePlatforms } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { cameBack, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { pointOut } from '../../lib/motion.js';
import { stickTop } from '../../lib/stick.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { usePinch } from '../../lib/usePinch.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Empty, Skeleton, toast } from '../../components/feedback.jsx';
import { Pagination } from '../../components/media.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { NotFound } from '../../layout/PageStates.jsx';
import { DropHere } from '../../features/search/DropHere.jsx';
import { MissingModel } from '../../features/search/MissingModel.jsx';
import { usePictureIntake } from '../../features/search/usePicture.js';
import { columnsFor, filesOn, firstFiles, isNarrowed, layPage, likelyWidth, mostColumns, opened, partFor, placeOf, queryOf, scopeOf, unfoldTo, waysOf } from './plan.js';
import { useInMidst, useStill } from './useStill.js';
import { arrive, arrived, keep } from './ways.js';
import { Arrivals } from './Arrivals.jsx';
import { ChosenFiles } from './ChosenFiles.jsx';
import { Parts } from './Parts.jsx';
import { Room } from './Room.jsx';
import { Tools } from './Tools.jsx';
import { Section } from './Section.jsx';
import s from './MultimediaPage.module.css';

const NONE = new Set();
const SEARCH = 52;               // px of the tools that are scrolled away on a phone: the row with the search field
/** Read what the page opens with, so that it is there as a whole. */
export const prepareMultimedia = (part) => { const state = opened(part); return preloadMultimedia(queryOf(state, {}), state.scope, firstFiles(state)); };

/**
 * Every picture, video and recording of the library, of a platform or of an author, on one wall: in the order of the
 * library, with a wall for each author, or as they were searched for. platformId, authorId: what it opens with.
 */
export function MultimediaPage({ platformId, authorId }) {
  const part = { platformId, authorId }, address = paths.multimedia(part);
  const [state, setState] = useState(() => arrive(part));
  useEffect(arrived, []);
  if (state.scope !== scopeOf(part)) setState(arrive(part, state));
  useEffect(() => keep(address, state), [address, state]);
  const { data: authors } = useAuthorList();
  const t = useT();
  if (authorId && authors && !authors.some((a) => a.id === authorId)) return <Missing title={t('author.notFound')} />;
  return <Multimedia part={part} address={address} state={state} setState={setState} author={authors?.find((a) => a.id === authorId)} />;
}
function Missing({ title }) {
  usePageMeta({ page: 'multimedia', scope: 'home', overArt: false, artHeight: 0 });
  return <NotFound title={title} />;
}

function Multimedia({ part, address, state, setState, author }) {
  const t = useT();
  const fmt = useFormat();
  const { open, stack } = useOverlays();
  const { data: platforms } = usePlatforms();
  const { ready } = useIndexing();
  const can = { text: !!ready.text, image: !!ready.image };
  const query = queryOf(state, can);
  const { found: newest, done, failed, view: saved } = useMultimedia(query, state.scope, firstFiles(state));

  // ---------------------------------------------------------------- changing what is shown
  // the controls answer at once; the wall follows as soon as the files for it are there
  const [pending, startTransition] = useTransition();
  const [shown, showAhead] = useOptimistic(state);
  const latest = useRef(state);
  latest.current = shown;
  const placing = useRef(false);                  // the wall changes: begin at its top
  const set = useCallback((patch) => startTransition(() => {
    const next = { ...latest.current, page: 1, unfolded: {}, ...patch };
    latest.current = next;
    placing.current = true;
    showAhead(next);
    setState(next);
  }), [showAhead, setState]);
  /** Other platforms and authors. Those with an address of their own are gone to, so that there is a way back. */
  const setScope = (platformIds, authorIds) => {
    const to = partFor(platformIds, authorIds);
    if (to && paths.multimedia(to) !== address) navigate(paths.multimedia(to)); else set({ platforms: platformIds, authors: authorIds });
  };
  const [own, setOwn] = useState(null);           // the page settings as they were changed here; they are saved in the background
  const view = own?.scope === state.scope ? own.view : saved;
  const setView = (patch) => { const next = { ...view, ...patch }; setOwn({ scope: state.scope, view: next }); mediaActions.saveView(state.scope, next); };
  const asked = queryOf(shown, can), ways = waysOf(asked, JSON.stringify(asked) === JSON.stringify(query) ? newest : null, { done, failed });

  // ---------------------------------------------------------------- the page
  const [wall, width] = useWidth();
  const columns = columnsFor(width, view.columns), most = mostColumns(width);
  const narrow = useNarrow();
  const pinch = usePinch((d) => { const next = Math.min(most, Math.max(2, columns - d)); if (next !== columns) setView({ columns: next }); }, '[data-media]');
  const [picked, setPicked] = useState(NONE);
  const [choosing, setChoosing] = useState(false);
  const selecting = choosing || picked.size > 0;
  const top = useRef(null);
  const past = useInMidst(top);
  const large = !!stack.lightbox?.open, viewing = useRef(large);
  viewing.current = large;
  const { found, arrived: waiting, take } = useStill(newest, JSON.stringify(query), past || selecting || large, (all) => filesOn(all, { ...state, columns }));
  const plan = useMemo(() => layPage(found, { page: state.page, unfolded: state.unfolded, columns }), [found, state.page, state.unfolded, columns]);
  const files = useMemo(() => plan.sections.flatMap(({ from, to }) => found.ids.slice(from, to)), [found, plan]);
  const get = useMediaItems(files);
  const now = useRef(null);
  now.current = { found, state, plan, columns };
  /** Show a page that needs other files, once they are there. */
  const goTo = useCallback((place) => startTransition(async () => {
    showAhead({ ...latest.current, ...place });
    for (let ready; ready !== now.current.found;) {              // more can be found while the files are read
      ready = now.current.found;
      await mediaActions.load(filesOn(ready, { ...now.current.state, ...place, columns: now.current.columns })).catch(() => {});
    }
    startTransition(() => setState((x) => ({ ...x, ...place })));
  }), [showAhead, setState]);
  const turn = (page) => { placing.current = true; goTo({ page }); };

  // ---------------------------------------------------------------- choosing files
  const setMany = useCallback((ids, to) => setPicked((cur) => { const next = new Set(cur); for (const id of ids) (to ? next.add(id) : next.delete(id)); return next; }), []);
  const stopSelecting = useCallback(() => { setPicked(NONE); setChoosing(false); }, []);
  const pick = useRowPicking({ order: found.ids, isOn: (id) => picked.has(id), set: setMany });
  useEscape(selecting, stopSelecting);
  useEffect(() => stopSelecting(), [state.scope, stopSelecting]);

  // ---------------------------------------------------------------- where things are
  const target = useRef(null);                    // a file to bring into view, once the wall it hangs on is there
  const wanted = useRef(false);                   // it is what somebody came here for
  const reach = useCallback(() => {
    const el = target.current && wall.current.querySelector(`[data-media="${target.current}"]`);
    if (!el) return;
    target.current = null;
    const { top: y, bottom } = el.getBoundingClientRect();
    if (y < 180 || bottom > innerHeight - 20) el.scrollIntoView({ block: 'center' });
    if (wanted.current) { wanted.current = false; pointOut(el); }
    // out of the lightbox the keys go on from here, not from where it was opened
    const { activeElement, body } = document;
    if (!viewing.current && (activeElement === body || activeElement.closest('main [data-media]'))) el.querySelector('[data-face]').focus({ preventScroll: true });
  }, [wall]);
  /** Have a file on the wall and in view: where the lightbox is, the wall behind it is too. */
  const follow = useCallback((id) => {
    const { found: { ids }, state: cur, plan: { page } } = now.current, i = ids.indexOf(id);
    if (i < 0) return;
    target.current = id;
    const place = placeOf(now.current.found, i, { unfolded: cur.unfolded, columns: now.current.columns });
    if (place.page !== page || place.unfolded !== cur.unfolded) goTo(place); else reach();
  }, [goTo, reach]);
  useLayoutEffect(() => {
    if (placing.current) {
      placing.current = false;
      const y = top.current.getBoundingClientRect().top + window.scrollY - stickTop() + (narrow ? SEARCH : 0);
      if (window.scrollY > y) window.scrollTo({ top: y });
    }
    reach();
  }, [found, plan, state, reach]); // eslint-disable-line react-hooks/exhaustive-deps
  const scope = useRef(state.scope);
  useLayoutEffect(() => {
    if (scope.current === state.scope) return;
    scope.current = state.scope;
    if (!cameBack()) window.scrollTo({ top: Math.min(window.scrollY, top.current.getBoundingClientRect().top + window.scrollY - stickTop()) });
  }, [state.scope]);
  useEffect(() => { if (state.at) { wanted.current = true; follow(state.at); setState((x) => ({ ...x, at: null })); } }, [state.at, follow, setState]);

  // ---------------------------------------------------------------- the lightbox, over everything that was found
  const setLatest = useRef(set);
  setLatest.current = set;
  const chosen = useRef(null);
  chosen.current = { picked, get, select: t('multimedia.select') };
  const on = useMemo(() => {
    const search = (like) => setLatest.current({ like, kind: null });
    const view = (id, more) => {
      const { ids, starts, moments } = now.current.found;
      open('lightbox', { ids, starts, moments, at: Math.max(0, ids.indexOf(id)), onMove: follow, onAlike: ({ url, name }) => search({ url, name }), ...more });
    };
    /** What the menu of a file is about: with several chosen, all of them. */
    const subject = (item) => {
      const { picked: some, get: read, select } = chosen.current;
      return some.size > 1 && some.has(item.id) ? { type: 'several', files: true, ids: [...some], looks: [...some].slice(0, 12).map((id) => read(id)?.preview).filter(Boolean) }
        : { type: 'file', at: 'multimedia', file: item, post: item.post, author: item.author, view, search, also: [[{ icon: 'select', label: select, onClick: () => setMany([item.id], true) }]] };
    };
    return { view, pick, setMany, subject, only: (authorId) => () => navigate(paths.multimedia({ authorId })), play: () => view(now.current.found.ids[now.current.plan.sections[0]?.from ?? 0], { play: true }) };
  }, [open, follow, pick, setMany]);

  // ---------------------------------------------------------------- searching with a picture
  const [refused, setRefused] = useState(null);   // 'fuzzy' | 'image': what was asked for and has no model
  const allowed = useCallback(() => setRefused(null), []);
  // The picture stays available while a page in the back stack uses it.
  const intake = usePictureIntake({
    allowed: can.image, onPicture: (like) => { setRefused(null); set({ like, sort: 'library' }); }, onRefused: () => setRefused('image'), onBad: () => toast(t('search.notImage'), { tone: 'warn' }),
  });

  /** A picture from the room: within everything there is, if it is found here, else among those that hang there. */
  const viewHung = (files, id) => { if (found.ids.includes(id)) on.view(id); else open('lightbox', { ids: files.map((f) => f.id), starts: files.map((_, i) => i), at: files.findIndex((f) => f.id === id) }); };
  const whole = useMemo(() => ({ platforms: part.platformId ? [part.platformId] : [], authors: part.authorId ? [part.authorId] : [] }), [part.platformId, part.authorId]);
  // An unfiltered wall already includes totals for the room. Avoid a second
  // request for the entire ID list, which can contain hundreds of thousands of files.
  const wholeWall = !isNarrowed(state) && state.platforms.join() === whole.platforms.join() && state.authors.join() === whole.authors.join();

  const [art, artHeight] = useHeight(460), [tools, toolsHeight] = useHeight(57);
  const platform = platforms?.find((p) => p.id === (author?.platformId ?? part.platformId));
  usePageMeta({
    page: 'multimedia', scope: author ? 'author' : 'home', authorId: author?.id, platformId: platform?.id, overArt: true, artHeight,
    crumbs: author ? [{ label: author.name, to: paths.author(author.id) }, { label: t('multimedia.title') }] : undefined,
  });

  const [quiet] = useState(cameBack);             // back from a post everything is simply there again
  const looking = !done || (found !== newest && !found.ids.length);               // or what was found is about to be hung
  const narrowed = isNarrowed(state), empty = !found.ids.length, walls = plan.sections.filter((x) => x.left != null), unfolded = walls.length > 0 && walls.every((x) => !x.folded);
  const unfoldAll = () => goTo({ unfolded: unfolded ? {} : { ...state.unfolded, ...Object.fromEntries(walls.map((x) => [x.group.author.id, state.unfolded[x.group.author.id] ?? unfoldTo()])) } });
  const clear = () => set({ text: '', like: null, kind: null, noted: false, unindexed: false });
  // months and authors have a heading; when there is only one author, the page says already whose files these are
  const headed = found.groups.length > 0 && !(found.groups[0].author && found.groups.length === 1 && state.authors.length === 1);
  let platformBefore = null;
  const menu = about(() => ({ type: 'page', also: empty ? [] : [[{ icon: 'select', label: t('multimedia.select'), onClick: () => setChoosing(true) }, { icon: 'slides', label: t('multimedia.slideshow'), onClick: on.play }]] }));
  return (
    <div className={s.page} style={{ '--tools-h': `${toolsHeight}px` }} {...intake.dropping} {...menu}>
      <Room key={state.scope} ref={art} scope={whole} totals={wholeWall ? newest.counts : null} author={author} platform={author ? null : platform} onView={viewHung} search={(like) => set({ like, kind: null })} />
      <div ref={top} />
      <Tools ref={tools} state={shown} ways={ways} set={set} setScope={setScope} view={view} setView={setView} columns={columns} most={most} can={can}
        onRefused={setRefused} onPicture={intake.choose} onPaste={intake.paste} selecting={selecting} onSelect={() => (selecting ? stopSelecting() : setChoosing(true))} onPlay={empty ? null : on.play} />

      <div ref={scrollsUnlessHeld} className={s.body}>
        {refused && <MissingModel what={refused} className={s.missing} onArrived={allowed} onClose={() => setRefused(null)} />}
        {found.parts.length > 1 && <Parts parts={found.parts} key={state.scope} />}
        {(!empty || (looking && query.text)) && (
          <div className={s.sum}>
            <span className="num" role="status">
              {empty ? t('search.noneWords') : t(looking ? 'multimedia.soFar' : 'multimedia.files', { n: fmt.number(found.ids.length) })}{plan.walls && `${t('stats.comma')}${t('multimedia.authors', { n: fmt.number(found.groups.length) })}`}
              {found.similar > 0 && `${t('stats.comma')}${t(found.similar < found.ids.length ? 'multimedia.similar' : 'multimedia.allSimilar', { n: fmt.number(found.similar) })}`}
              {!done && <i>{t('search.moreSimilar')}</i>}
            </span>
            {walls.length > 0 && <button type="button" onClick={unfoldAll}><Icon name={unfolded ? 'chevron-up' : 'chevron-down'} size={14} />{t(unfolded ? 'multimedia.foldAll' : 'multimedia.unfoldAll')}</button>}
          </div>
        )}
        <Arrivals ids={waiting} searched={!!query.text} low={headed} onShow={() => take(() => setState((x) => ({ ...x, at: waiting[0] })))} />
        <div ref={pinch} className={s.hung}><div ref={wall} className={s.walls} data-pending={pending} data-quiet={quiet}>
          {plan.sections.map((section) => {
            const { group } = section, by = group?.author, before = platformBefore;
            platformBefore = by?.platformId ?? null;
            return !empty && (
              <Section key={by?.id ?? group?.month ?? `${plan.page}:${state.sort}:${state.seed}`} section={section} found={found} get={get} width={width} columns={columns} view={view}
                heading={!headed ? null : { platform: by && !part.platformId && by.platformId !== before ? platforms?.find((p) => p.id === by.platformId) : null, wide: plan.walls && !part.platformId }}
                byline={!plan.walls && state.authors.length !== 1} picked={picked} selecting={selecting} on={on}
                onUnfold={() => goTo({ unfolded: { ...state.unfolded, [by.id]: unfoldTo(state.unfolded[by.id]) } })}
                onFold={() => goTo({ unfolded: { ...state.unfolded, [by.id]: undefined } })} />
            );
          })}
        </div></div>
        {empty && (looking ? <div className={s.places} style={{ '--columns': columns }} aria-hidden="true">{Array.from({ length: columns }, (_, i) => <Skeleton key={i} />)}</div>
          : <Nothing narrowed={narrowed} state={state} searched={found.searched} onClear={clear} />)}
        <div className={s.pager}>
          <Pagination page={Math.min(shown.page, plan.pageCount)} pageCount={plan.pageCount} onChange={turn} labels={{ nav: t('common.pages'), prev: t('common.prev'), next: t('common.next') }} />
        </div>
      </div>

      <ChosenFiles picked={picked} ids={found.ids} get={get} onAll={() => setPicked(new Set(found.ids))} onDone={stopSelecting} />
      <DropHere over={intake.over} allowed={can.image} />
    </div>
  );
}

/** Nothing to show: because there is nothing, or because of what was asked for. */
function Nothing({ narrowed, state, searched, onClear }) {
  const t = useT();
  const { open } = useOverlays();
  if (!narrowed) return <Empty title={t('multimedia.emptyTitle')} action={<Button variant="primary" icon="sync" onClick={() => open('sync', { scope: 'home' })}>{t('bar.sync')}</Button>}>{t('multimedia.emptyBody')}</Empty>;
  const unread = state.like && !searched;         // there was no picture to compare it with
  return (
    <Empty title={t(state.like ? (unread ? 'search.noneIndexed' : 'search.noneImage') : 'multimedia.noneTitle')} action={<>
      {unread && <Button variant="primary" icon="index" onClick={() => open('index', { pick: true, authorId: state.authors.length === 1 ? state.authors[0] : undefined })}>{t('search.goIndex')}</Button>}
      <Button icon="undo" onClick={onClear}>{t('multimedia.clear')}</Button>
    </>}>{!state.like && t('multimedia.noneBody')}</Empty>
  );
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
/** → [ref, height] */
function useHeight(first) {
  const ref = useRef(null);
  const [height, setHeight] = useState(first);
  useLayoutEffect(() => {
    const ro = new ResizeObserver(() => setHeight(ref.current?.offsetHeight ?? first));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, [first]);
  return [ref, height];
}
