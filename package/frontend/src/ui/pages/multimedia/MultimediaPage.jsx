import { useCallback, useEffect, useLayoutEffect, useMemo, useOptimistic, useRef, useState, useTransition } from 'react';
import { MEDIA_PAGE_SIZES, mediaActions, preloadMultimedia, useAuthorList, useIndexing, useMediaItems, useMediaSearch, useMultimedia, usePlatforms } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { cameBack, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { calm, pointOut } from '../../lib/motion.js';
import { pageWidth, stickTop } from '../../lib/stick.js';
import { useSlim } from '../../lib/useNarrow.js';
import { usePinch } from '../../lib/usePinch.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Button } from '../../components/controls.jsx';
import { Empty, toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { PageFoot } from '../../components/paging.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { NotFound } from '../../layout/PageStates.jsx';
import { DropHere } from '../../features/search/DropHere.jsx';
import { MissingModel } from '../../features/search/MissingModel.jsx';
import { SearchLanes } from '../../features/search/SearchProgress.jsx';
import { usePictureIntake } from '../../features/search/usePicture.js';
import { columnsFor, filesOn, firstFiles, isFiltered, layPage, listOf, mostColumns, opened, placeOf, placesOf, questionOf, scopeOf } from './plan.js';
import { useInMidst, useStill } from './useStill.js';
import { arrive, arrived, keep } from './ways.js';
import { Arrivals } from './Arrivals.jsx';
import { ChosenFiles } from './ChosenFiles.jsx';
import { Parts } from './Parts.jsx';
import { Room } from './Room.jsx';
import { Tools } from './Tools.jsx';
import { Walls } from './Walls.jsx';
import s from './MultimediaPage.module.css';

const NONE = new Set(), NOTHING = [];
const SEARCH = 52;               // px of the tools that are scrolled away where they have two rows: the one with the search box
/** Read what the page opens with, so that it is there as a whole. */
export const prepareMultimedia = (part) => { const state = opened(part); return preloadMultimedia(listOf(part, state), state.scope, firstFiles(state)); };

/**
 * Every picture, video and recording of the library, of a platform or of an author, a page at a time: in the order of the library, with a wall
 * for each author, or as they were searched for. platformId, authorId: what it is about
 */
export function MultimediaPage({ platformId, authorId }) {
  const part = useMemo(() => ({ platformId, authorId }), [platformId, authorId]), address = paths.multimedia(part);
  const [state, setState] = useState(() => arrive(part));
  useEffect(arrived, []);
  if (state.scope !== scopeOf(part)) setState(arrive(part, state));
  useEffect(() => keep(address, state), [address, state]);
  const { data: authors } = useAuthorList();
  const t = useT();
  if (authorId && authors && !authors.some((a) => a.id === authorId)) return <Missing title={t('author.notFound')} />;
  return <Multimedia part={part} state={state} setState={setState} authors={authors} />;
}
function Missing({ title }) {
  usePageMeta({ page: 'multimedia', scope: 'home', overArt: false, artHeight: 0 });
  return <NotFound title={title} />;
}

function Multimedia({ part, state, setState, authors }) {
  const t = useT();
  const fmt = useFormat();
  const slim = useSlim();
  const { open, stack } = useOverlays();
  const { data: platforms } = usePlatforms();
  const { ready, unindexed } = useIndexing();
  const can = { text: !!ready.text, image: !!ready.image };
  const author = authors?.find((a) => a.id === part.authorId), platform = platforms?.find((p) => p.id === (author?.platformId ?? part.platformId));

  // ---------------------------------------------------------------- what there is, and what is found in it
  const question = questionOf(part, state, can), searched = !!question;
  const [before, setBefore] = useState({ scope: state.scope, list: listOf(part, state) });
  // while something is searched for, what hung there before is not asked for in every way that is narrowed down
  const list = searched && before.scope === state.scope ? before.list : listOf(part, state), listing = JSON.stringify(list);
  if (before.scope !== state.scope || JSON.stringify(before.list) !== listing) setBefore({ scope: state.scope, list });
  const { found: listed, view: saved } = useMultimedia(list, state.scope, firstFiles(state));
  const search = useMediaSearch(question, authors);
  const answered = searched && search.question, newest = answered ? search.found : listed;      // until the first answer it is what hung there before
  const looking = searched && (search.pending || !search.found.done);

  // ---------------------------------------------------------------- changing what is shown
  // the controls answer at once; the walls follow as soon as the files for them are there
  const [reading, startTransition] = useTransition();
  const [shown, showAhead] = useOptimistic(state);
  const latest = useRef(state), turns = useRef(0);          // turns: what was asked for last is what counts
  latest.current = shown;
  const set = useCallback((patch) => startTransition(() => {
    const was = latest.current, next = { ...was, page: 1, whole: {}, deal: was.deal + 1, ...patch };
    latest.current = next;
    turns.current++;
    showAhead(next);
    setState(next);
  }), [showAhead, setState]);
  const [own, setOwn] = useState(null);           // the page settings as they were changed here; they are saved in the background
  const view = own?.scope === state.scope ? own.view : saved;
  const walls = useRef(null);
  /** file: the one that has to stay where it is, if it is not the one that is looked at */
  const setView = (patch, file) => { walls.current?.hold(file); const next = { ...view, ...patch }; setOwn({ scope: state.scope, view: next }); mediaActions.saveView(state.scope, next); };

  // ---------------------------------------------------------------- the page
  const [art, artHeight] = useHeight(460), [tools, toolsHeight] = useHeight(58), [body, width] = useWidth();
  const columns = columnsFor(width, view.columns), most = mostColumns(width), { pageSize } = view;
  const pinch = usePinch((d) => { const next = Math.min(most, Math.max(2, columns - d)); if (next !== columns) setView({ columns: next }); }, '[data-pick]');
  const [picked, setPicked] = useState(NONE);
  const [choosing, setChoosing] = useState(false);
  const selecting = choosing || picked.size > 0;
  const top = useRef(null);
  const past = useInMidst(top);
  const large = !!stack.lightbox?.open, viewing = useRef(large);
  viewing.current = large;
  const hanging = { page: state.page, pageSize, whole: state.whole, columns };
  const { found, arrived: waiting, take } = useStill(newest, answered ? search.question : listing, past || selecting || large, (all) => filesOn(all, hanging));
  const plan = useMemo(() => layPage(found, { page: state.page, pageSize, whole: state.whole, columns }), [found, state.page, pageSize, state.whole, columns]);
  const now = useRef(null);
  now.current = { found, state, plan, hanging };
  /** Show a page that needs other files, once they are there. */
  const goTo = useCallback((place) => startTransition(async () => {
    const turn = ++turns.current;
    showAhead({ ...latest.current, ...place });
    for (let ready; ready !== now.current.found;) {              // more can be found while the files are read
      ready = now.current.found;
      await mediaActions.load(filesOn(ready, { ...now.current.hanging, ...place })).catch(() => {});
    }
    if (turn === turns.current) startTransition(() => setState((x) => ({ ...x, ...place })));
  }), [showAhead, setState]);
  /** What is looked at is on the other page as well, and stays where it is. */
  const resize = (size) => {
    const first = plan.page > 1 ? found.ids[plan.sections[0].from] : null, file = walls.current?.lookedAt() ?? first;
    setView({ pageSize: size }, file);
    setState((x) => ({ ...x, page: file ? placeOf(found, found.ids.indexOf(file), { ...hanging, pageSize: size }).page : 1 }));
  };
  const covered = useCallback(() => stickTop() + tools.current.offsetHeight - (slim ? SEARCH : 0), [tools, slim]);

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
    if (target.current && walls.current?.reveal(target.current, (el) => {
      if (wanted.current) { wanted.current = false; pointOut(el); }
      // out of the lightbox the keys go on from here, not from where it was opened
      const { activeElement, body: page } = document;
      if (!viewing.current && (activeElement === page || activeElement.closest('main [data-media]'))) el.querySelector('[data-face]').focus({ preventScroll: true });
    })) target.current = null;
  }, []);
  /** Have a file on the wall and in view: where the lightbox is, the wall behind it is too. */
  const follow = useCallback((id) => {
    const { found: all, state: cur, plan: { page }, hanging: place } = now.current, i = all.ids.indexOf(id);
    if (i < 0) return;
    target.current = id;
    const to = placeOf(all, i, place);
    if (to.page !== page || to.whole !== cur.whole) goTo(to); else reach();
  }, [goTo, reach]);
  useLayoutEffect(reach, [found, plan, state, reach]);
  // other files come in one after the other, and are looked at from the first one on; whoever comes back finds everything as it was
  const showing = `${state.scope}:${state.deal}`, fresh = useFresh(showing), waits = searched && search.pending;
  const [back, setBack] = useState(() => cameBack() && showing);
  const last = useRef({ showing, scope: state.scope, searched });
  useLayoutEffect(() => {
    const was = last.current;
    if (was.showing === showing || (waits && was.scope === state.scope)) return;
    last.current = { showing, scope: state.scope, searched };
    if (was.scope !== state.scope && cameBack()) { setBack(showing); return; }
    const to = scrollY + top.current.getBoundingClientRect().top - stickTop(), rest = was.scope === state.scope && slim ? SEARCH : 0;
    // what is found for the first words comes up to where it can be seen
    if (searched && !was.searched) window.scrollTo({ top: to, behavior: scrollY > to || calm() ? 'instant' : 'smooth' });
    else if (scrollY > to + rest) window.scrollTo({ top: to + rest });
  }, [showing, waits]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (state.at) { wanted.current = true; follow(state.at); setState((x) => ({ ...x, at: null })); } }, [state.at, follow, setState]);

  // ---------------------------------------------------------------- the lightbox, over everything that was found
  const near = useMediaItems(NOTHING);            // what was read of a file so far, wherever it was needed
  const setLatest = useRef(set);
  setLatest.current = set;
  const chosen = useRef(null);
  chosen.current = { picked, get: near, select: t('multimedia.select') };
  const on = useMemo(() => {
    const like = (x) => setLatest.current({ like: x, kind: null });
    const show = (id, more) => {
      const { ids, starts, moments, reasons } = now.current.found;
      open('lightbox', { ids, starts, moments, noted: reasons?.[id]?.field === 'notes', at: Math.max(0, ids.indexOf(id)), onMove: follow, onAlike: ({ url, name }) => like({ url, name }), ...more });
    };
    /** What the menu of a file is about: with several chosen, all of them. */
    const subject = (item) => {
      const { picked: some, get: read, select } = chosen.current;
      return some.size > 1 && some.has(item.id) ? { type: 'several', files: true, ids: [...some], looks: [...some].slice(0, 12).map((id) => read(id)?.preview).filter(Boolean) }
        : { type: 'file', at: 'multimedia', file: item, post: item.post, author: item.author, view: show, search: like, also: [[{ icon: 'select', label: select, onClick: () => setMany([item.id], true) }]] };
    };
    return {
      view: show, pick, setMany, subject, like, only: (authorId) => navigate(paths.multimedia({ authorId })),
      unfold: (way) => goTo({ whole: { ...now.current.state.whole, [way]: true } }),
      play: () => show(now.current.found.ids[now.current.plan.sections.find((x) => x.to > x.from)?.from ?? 0], { play: true }),
    };
  }, [open, follow, goTo, pick, setMany]);

  // ---------------------------------------------------------------- searching
  const [refused, setRefused] = useState(null);   // 'fuzzy' | 'image': what was asked for and has no model
  const allowed = useCallback(() => setRefused(null), []);
  // The picture stays available while a page in the back stack uses it.
  const intake = usePictureIntake({
    allowed: can.image, onPicture: (like) => { setRefused(null); set({ like }); }, onRefused: () => setRefused('image'), onBad: () => toast(t('search.notImage'), { tone: 'warn' }),
  });
  const within = author ? { mark: <Avatar src={author.avatar} name={author.name} size={19} />, name: author.name } : platform && { mark: <PlatformMark platform={platform} size={18} />, name: platform.name };
  const everywhere = () => navigate(paths.multimedia());
  /** To what was found one way. */
  const toWay = (way) => { const group = found.groups.find((g) => g.way === way); if (group) follow(found.ids[group.start]); };
  const first = plan.sections.find((x) => x.to > x.from)?.from;
  // from the search box the keys go on to the first file, once what was typed last has been looked for
  const [left, setLeft] = useState(null);
  useEffect(() => {
    if (left == null || (left === shown.text.trim() && (left !== state.text.trim() || waits))) return;
    setLeft(null);
    if (left === shown.text.trim() && first != null) follow(found.ids[first]);
  }, [left, shown.text, state.text, waits, found, first, follow]);

  usePageMeta({
    page: 'multimedia', scope: author ? 'author' : 'home', authorId: author?.id, platformId: platform?.id, overArt: true, artHeight,
    crumbs: author ? [{ label: author.name, to: paths.author(author.id) }, { label: t('multimedia.title') }] : undefined,
  });

  /** A picture from the room: within everything there is, if it is found here, else among those that hang there. */
  const viewHung = (files, id) => { if (found.ids.includes(id)) on.view(id); else open('lightbox', { ids: files.map((f) => f.id), starts: files.map((_, i) => i), at: files.findIndex((f) => f.id === id) }); };
  const whole = useMemo(() => placesOf(part), [part]);
  const empty = !found.ids.length, { parts } = answered ? search.found : listed;
  const clear = () => set({ text: '', like: null, kind: null, noted: false, unindexed: false });
  // months, authors and ways to search have a heading; when there is only one author, the page says already whose files these are
  const group = plan.sections[0]?.group, headed = !!group && !(part.authorId && group.author);
  const paging = { texts: 'multimedia.pages', page: Math.min(shown.page, plan.pageCount), pageCount: plan.pageCount, pageSize, sizes: MEDIA_PAGE_SIZES, total: plan.total, onPage: (page) => goTo({ page, deal: state.deal + 1 }), onPageSize: resize };
  const menu = about(() => ({ type: 'page', also: empty ? [] : [[{ icon: 'select', label: t('multimedia.select'), onClick: () => setChoosing(true) }, { icon: 'slides', label: t('multimedia.slideshow'), onClick: on.play }]] }));
  return (
    <div className={s.page} style={{ '--tools-h': `${toolsHeight}px` }} {...intake.dropping} {...menu}>
      {/* an unfiltered list has the totals for the room already, and can be too long to be asked for twice */}
      <Room key={state.scope} ref={art} scope={whole} totals={list.kind || list.noted || list.unindexed ? null : listed.counts} author={author} platform={author ? null : platform} onView={viewHung} onPlay={empty ? null : on.play} search={on.like} />
      <div ref={top} />
      <Tools ref={tools} state={shown} set={set} counts={searched ? null : listed.counts} scoped={!!part.authorId} view={view} setView={setView} columns={columns} most={most} paging={paging}
        selecting={selecting} onSelect={() => (selecting ? stopSelecting() : setChoosing(true))}
        search={{ within: within && { ...within, onLeave: everywhere }, ways: search.found.ways, can, onRefused: setRefused, onPicture: intake.choose, onPaste: intake.paste, onDone: setLeft }} />

      <div ref={scrollsUnlessHeld} className={s.body} data-quiet={back === showing}>
        {refused && <MissingModel what={refused} className={s.missing} onArrived={allowed} onClose={() => setRefused(null)} />}
        {searched && search.found.ways.length > 1 && <SearchLanes ways={search.found.ways} className={s.lanes} onGo={toWay} />}
        {parts.length > (answered ? 0 : 1) && <Parts parts={parts} named={!!answered} key={`${state.scope}:${!!answered}`} />}
        <p className="sr-only" role="status">{searched ? t(looking ? 'search.soFar' : 'search.results', { n: search.found.ids.length }) : ''}</p>
        {answered && empty && parts.length > 0 && <p className={s.none}>{t('search.noneWords')}</p>}
        <Arrivals ids={waiting} searched={searched} low={headed} onShow={() => take(() => setState((x) => ({ ...x, at: waiting[0] })))} />
        <div ref={pinch} className={s.hung}><div ref={body} className={s.walls} data-pending={reading || waits}>
          <Walls ref={walls} found={found} sections={plan.sections} width={width} columns={columns} view={view} headed={headed} covered={covered} fresh={fresh} on={on}
            byline={!part.authorId && !group?.author} platforms={part.authorId || part.platformId ? null : platforms} picked={picked} selecting={selecting} />
        </div></div>
        {empty && !looking && !(answered && parts.length > 0) && <Nothing state={state} part={part} searched={searched} found={search.found} onClear={clear} />}
        {answered && question.fuzzy && question.text && !looking && !empty && unindexed > 0 && (
          <p className={s.left}><span className="num">{t('search.notIndexed', { n: fmt.number(unindexed) })}</span><button type="button" onClick={() => open('index', { filter: 'none', pick: true })}>{t('search.goIndex')}</button></p>
        )}
        <PageFoot {...paging} />
      </div>

      <ChosenFiles picked={picked} ids={found.ids} onAll={() => setPicked(new Set(found.ids))} onDone={stopSelecting} />
      <DropHere over={intake.over} allowed={can.image} />
    </div>
  );
}

/** Nothing to show: because there is nothing, or because of what was asked for. */
function Nothing({ state, part, searched, found, onClear }) {
  const t = useT();
  const { open } = useOverlays();
  if (!searched && !isFiltered(state)) return <Empty title={t('multimedia.emptyTitle')} action={<Button variant="primary" icon="sync" onClick={() => open('sync', { scope: 'home' })}>{t('bar.sync')}</Button>}>{t('multimedia.emptyBody')}</Empty>;
  const failed = searched && found.ways.some((w) => w.state === 'failed'), only = searched && !state.text.trim();
  const unread = only && !failed && !found.searched;         // there was no picture to compare it with
  return (
    <Empty title={t(failed ? 'search.failed' : only ? (unread ? 'search.noneIndexed' : 'search.noneImage') : 'multimedia.noneTitle')} action={<>
      {unread && <Button variant="primary" icon="index" onClick={() => open('index', { pick: true, authorId: part.authorId })}>{t('search.goIndex')}</Button>}
      <Button icon="undo" onClick={onClear}>{t('multimedia.clear')}</Button>
    </>}>{!only && !failed && t('multimedia.noneBody')}</Empty>
  );
}

/** True for a moment after other files were dealt: they come in one after the other, and everything that comes near later is simply there. */
function useFresh(deal) {
  const [over, setOver] = useState(null);
  useEffect(() => { const timer = setTimeout(() => setOver(deal), 1100); return () => clearTimeout(timer); }, [deal]);
  return over !== deal;
}
/** → [ref, width] of an element, kept up to date. */
function useWidth() {
  const ref = useRef(null);
  const [width, setWidth] = useState(pageWidth);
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
