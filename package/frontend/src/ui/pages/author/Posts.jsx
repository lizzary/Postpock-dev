import { ViewTransition, memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { PAGE_SIZES, libraryActions, onDataEvent, postsOn, useAuthorView, usePosts } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { Link, cameBack, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { pageCountOf, pageOf } from '../../lib/pages.js';
import { pageWidth, stickTop } from '../../lib/stick.js';
import { useGlide } from '../../lib/useGlide.js';
import { useKept } from '../../lib/useKept.js';
import { isTouch, useNarrow, useSlim } from '../../lib/useNarrow.js';
import { usePinch } from '../../lib/usePinch.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Tick } from '../../components/controls.jsx';
import { Empty } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { PageFoot } from '../../components/paging.jsx';
import { SelectionBar } from '../../components/SelectionBar.jsx';
import { useDeletePosts } from '../../features/deletion/useDeletePosts.js';
import { KeepButton } from '../../features/favorites/KeepButton.jsx';
import { Star } from '../../features/favorites/Star.jsx';
import { LEAST, cropFor, hangRows, mostPerRow, textFor } from './arrange.js';
import { Tools } from './Tools.jsx';
import { useRearrange } from './useRearrange.js';
import s from './Posts.module.css';

const NONE = new Set();
const HEADINGS = 52;             // px of the toolbar that are scrolled away where it has two rows: only the second one stays
const TOOLS = 60;                // px: about as high as what stays

/** The page of posts each author was left on; back / forward reopens it (a fresh visit starts at page 1). */
const lastPage = new Map();
onDataEvent((topic) => { if (topic === 'reset') lastPage.clear(); });

/** The posts of an author, a page at a time. deleting: the author is, so that everything stays as it is until this page is left */
export function Posts({ author, deleting }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const narrow = useNarrow(), slim = useSlim();
  const [view, setView] = useAuthorView(author.id);

  // ---------------------------------------------------------------- which posts are shown
  // what is on show stays until what was asked for in its place is there; the controls follow at once
  const [shown, setShown] = useState(() => {
    if (!cameBack()) lastPage.delete(author.id);      // a fresh visit starts over
    return { ...postsOn(lastPage.get(author.id) ?? 1, view), deal: 0 };
  });
  const [asked, setAsked] = useState(shown);
  const data = useKept(usePosts(author.id, shown), deleting);
  // back from a post the cards are simply there, so its cover can settle into its card; another page is dealt anew
  const [quiet, setQuiet] = useState(cameBack);
  const [redealt, setRedealt] = useState(0);          // in another layout the cards come in anew
  const grid = useRef(null), section = useRef(null), start = useRef(null);
  const covered = useCallback(() => stickTop() + TOOLS, []);
  const { hold, lookedAt } = useRearrange(grid, covered);
  const newest = useRef(shown), placing = useRef(false), gone = useRef(false);
  useEffect(() => { gone.current = false; return () => { gone.current = true; }; }, []);
  /** deal: these are other posts, which are looked at from the first one on; without it they are the same, or more or fewer of them */
  const show = async (patch, { deal = true } = {}) => {
    const next = { ...newest.current, ...patch, deal: newest.current.deal + deal };
    newest.current = next;
    setAsked(next);
    const there = await libraryActions.readPosts(author.id, next);
    if (gone.current || newest.current !== next) { libraryActions.releasePosts(author.id, next); return; }      // something else was asked for meanwhile
    if (!there) {                                     // it has been said why
      newest.current = shown;
      setAsked(shown);
      setView({ sort: shown.sort, pageSize: shown.pageSize, crop: !shown.whole });
      return;
    }
    if (deal) placing.current = true; else hold();
    setQuiet(!deal);
    setShown(next);
    lastPage.set(author.id, next.page);
  };
  useLayoutEffect(() => {
    if (!placing.current) return;
    placing.current = false;
    const y = start.current.getBoundingClientRect().top + window.scrollY - stickTop() + (slim ? HEADINGS : 0);
    if (window.scrollY > y) window.scrollTo({ top: y });
  }, [shown.deal, slim]);
  // the last posts of the last page were deleted
  useEffect(() => { if (!deleting && newest.current.page > data.pageCount) show({ page: data.pageCount }, { deal: false }); }, [data.pageCount, deleting]); // eslint-disable-line react-hooks/exhaustive-deps

  // ---------------------------------------------------------------- how they are shown
  const width = useWidth(section), most = mostPerRow(width, narrow), perRow = Math.min(most, narrow ? view.perRowPhone : view.perRow), single = view.layout === 'single';
  const set = ({ perRow: n, ...patch }) => {
    if (n) hold();
    setView({ ...patch, ...(n && { [narrow ? 'perRowPhone' : 'perRow']: n }) });
    if (patch.layout) { hold(false); setQuiet(false); setRedealt((x) => x + 1); }
    if (patch.sort) show({ sort: patch.sort, page: 1 });
    if (patch.crop != null) show({ whole: !patch.crop }, { deal: false });
    if (patch.pageSize) {                             // the post that is looked at is on the other page as well
      const i = Math.max(0, data.items.findIndex((p) => p.id === lookedAt()));
      show({ pageSize: patch.pageSize, page: pageOf((shown.page - 1) * shown.pageSize + i, patch.pageSize) }, { deal: false });
    }
  };
  const pinch = usePinch((d) => { const n = Math.min(most, Math.max(LEAST, perRow - d)); if (!single && n !== perRow) set({ perRow: n }); }, '[data-post]');
  const [late, setLate] = useState({});               // proportions of covers that were not there in time
  const onRatio = useCallback((id, ratio) => setLate((cur) => ({ ...cur, [id]: ratio })), []);
  const hung = useMemo(() => {
    if (!shown.whole) return null;
    const ratios = data.items.map((p) => p.cover && (p.cover.ratio ?? late[p.id]));
    return hangRows(ratios, single ? 1 : perRow, narrow);
  }, [shown.whole, data.items, late, single, perRow, narrow]);

  const [stuck, setStuck] = useState(false);
  useLayoutEffect(() => {
    const io = new IntersectionObserver(([e]) => setStuck(!e.isIntersecting), { rootMargin: `${(slim ? HEADINGS : 0) - stickTop() - 1}px 0px 0px 0px` });
    io.observe(start.current);
    return () => io.disconnect();
  }, [slim]);

  // ---------------------------------------------------------------- choosing posts, and deleting them
  const [picked, setPicked] = useState(NONE);
  const [choosing, setChoosing] = useState(false);
  const selecting = choosing || picked.size > 0;
  const setMany = useCallback((ids, to) => setPicked((cur) => { const next = new Set(cur); for (const id of ids) (to ? next.add(id) : next.delete(id)); return next; }), []);
  const stopSelecting = useCallback(() => { setPicked(NONE); setChoosing(false); }, []);
  const pick = useRowPicking({ order: data.items.map((p) => p.id), isOn: (id) => picked.has(id), set: setMany });
  useEscape(selecting, stopSelecting);
  const deletePosts = useDeletePosts();
  const holdPlaces = useGlide(grid, '[data-post]', data.items.map((p) => p.id).join());
  const [going, setGoing] = useState(NONE);            // those that are being deleted: their cards go first, then the others take their places
  useEffect(() => { if (going.size && !data.items.some((p) => going.has(p.id))) setGoing(NONE); }, [going, data.items]);
  const remove = async (ids) => {
    const posts = [...ids].map((id) => data.items.find((p) => p.id === id) ?? { id, authorId: author.id });
    let done = false;
    setGoing(new Set(ids));
    stopSelecting();
    holdPlaces();
    try { done = await deletePosts(posts, () => { setGoing(NONE); holdPlaces(); }); } finally { if (!done) setGoing(NONE); }
  };
  /** What the menu of a card is about. With several chosen, all of them. */
  const menuOf = (post) => (picked.size > 1 && picked.has(post.id)
    ? { type: 'several', ids: [...picked], looks: data.items.filter((p) => picked.has(p.id)).map((p) => p.cover?.url).filter(Boolean), also: [[{ icon: 'trash', label: t('common.delete'), danger: true, onClick: () => remove(picked) }]] }
    : { type: 'post', post: { id: post.id, title: post.title, cover: post.cover?.url ?? null, publishedAt: post.publishedAt }, author, also: [[{ icon: 'select', label: t('multimedia.select'), onClick: () => setMany([post.id], true) }], [{ icon: 'trash', label: t('deletion.post'), danger: true, onClick: () => remove([post.id]) }]] });
  const latest = useRef(menuOf);
  latest.current = menuOf;
  const subject = useCallback((post) => latest.current(post), []);

  const pageCount = pageCountOf(data.total, view.pageSize);
  const paging = { texts: 'author.pages', page: Math.min(asked.page, pageCount), pageCount, pageSize: view.pageSize, sizes: PAGE_SIZES, total: data.total, onPage: (page) => show({ page }), onPageSize: (pageSize) => set({ pageSize }) };
  return (
    <section ref={section} className={s.posts}>
      <div ref={start} aria-hidden="true" />
      <Tools author={author} paging={paging} view={view} set={set} perRow={perRow} most={most} stuck={stuck} selecting={selecting} onSelect={() => (selecting ? stopSelecting() : setChoosing(true))} />
      {data.total === 0 ? (
        <Empty title={t('author.emptyTitle')} action={<>
          <Button icon="sync" onClick={() => open('sync', { scope: 'author', authorId: author.id })}>{t('bar.sync')}</Button>
          <Button icon="import" onClick={() => open('import', { author })}>{t('import.action')}</Button>
          <Button variant="primary" icon="plus" onClick={() => open('addPost', { authorId: author.id })}>{t('author.addPost')}</Button>
        </>}>{t('author.emptyBody')}</Empty>
      ) : (
        <div ref={pinch} className={s.hung}><div ref={scrollsUnlessHeld}>
          <div ref={grid} key={`${shown.deal}:${redealt}`} className={s.grid} data-layout={view.layout} data-n={perRow} data-text={textFor(width, perRow)} data-whole={shown.whole} data-quiet={quiet} data-selecting={selecting} data-pending={asked !== shown} style={{ '--n': perRow, '--ratio': cropFor(perRow, narrow) }}>
            {data.items.map((post, i) => (
              <PostCard key={post.id} post={post} index={i} single={single} whole={shown.whole} share={hung?.[i].share} ratio={hung?.[i].ratio} picked={picked.has(post.id)} going={going.has(post.id)} selecting={selecting}
                pick={pick} subject={subject} onRatio={onRatio} />
            ))}
          </div>
        </div></div>
      )}
      <PageFoot {...paging} />
      <SelectionBar count={picked.size} says={(n) => t('sync.selected', { n: fmt.number(n) })} label={t('author.select')} onDone={stopSelecting}
        all={picked.size < data.total && { label: t('author.selectAll', { n: fmt.number(data.total) }), onClick: () => libraryActions.postIds(author.id).then((ids) => setMany(ids, true), () => {}) }}>
        <KeepButton ids={picked} onDone={stopSelecting} />
        <Button variant="ghost" size="sm" icon="trash" className={s.deleteChosen} onClick={() => remove(picked)}>{t('common.delete')}</Button>
      </SelectionBar>
    </section>
  );
}

/** How wide the inside of an element is, kept up to date. */
function useWidth(ref) {
  const [width, setWidth] = useState(pageWidth);
  useLayoutEffect(() => {
    const ro = new ResizeObserver(([e]) => setWidth(Math.round(e.contentRect.width)));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, [ref]);
  return width;
}

/**
 * whole: its cover is shown as it is, and share, ratio: how wide the card then is in its row, and the proportions of the cover (see
 * hangRows); onRatio(id, ratio): tells them once they are known, if they were not · pick(id): the handlers that choose it (see
 * useRowPicking) · subject(post): what its menu is about. While posts are chosen the whole card does that, instead of opening the
 * post. With a finger it begins by resting on a card.
 */
const PostCard = memo(function PostCard({ post, index, single, whole, share, ratio, picked, going, selecting, pick, subject, onRatio }) {
  const t = useT();
  const fmt = useFormat();
  const { id, title, subtitle, cover, counts: c, hidden, publishedAt } = post, { onPointerDown, onPointerEnter, onClick, onKeyDown } = pick(id);
  const choose = !selecting ? { onPointerDown: (e) => { if (e.pointerType === 'touch') onPointerDown(e); } } : { onPointerDown, onPointerEnter, onKeyDown, onClick: (e) => { e.preventDefault(); onClick(e); }, role: 'checkbox', 'aria-checked': picked, 'aria-label': title };
  const measure = whole && !cover?.ratio ? ({ currentTarget: img }) => onRatio(id, img.naturalWidth / img.naturalHeight) : undefined;
  return (
    <div className={s.item} data-post={id} data-pick={id} data-picked={picked} data-going={going} data-keeps="" style={{ '--i': Math.min(index, 14), ...(whole && { '--share': share, '--ratio': ratio }) }} inert={going} {...about(() => subject(post))}>
      <Link to={paths.post(id)} className={s.card} draggable={!selecting && !isTouch()} {...choose}>
        <div className={s.cover}>
          {cover ? (
            <ViewTransition default="none" name={`post-art-${id}`} share="morph">
              <Picture src={cover.url} fit={whole ? 'contain' : 'cover'} className={s.picture} onLoad={measure} />
            </ViewTransition>
          ) : <span className={`${s.words} kai`}>{subtitle || <Icon name="text" size={26} />}</span>}
          <span className={`${s.badges} num`}>
            {c.images > 0 && <span><Icon name="image" size={13} />{c.images}</span>}
            {c.videos > 0 && <span><Icon name="video" size={13} />{c.videos}</span>}
            {c.audio > 0 && <span><Icon name="audio" size={13} />{c.audio}</span>}
            {c.files > 0 && <span><Icon name="file" size={13} />{c.files}</span>}
          </span>
        </div>
        <div className={s.text}>
          <span className={s.dates}>
            <time dateTime={publishedAt}>{fmt.date(publishedAt.slice(0, 10))}</time>
            {hidden && <span className={s.only} title={t('post.only')}><Icon name="cloud-off" size={14} /><span>{t('post.only')}</span></span>}
          </span>
          <h3 className={s.title} title={title}>{title}</h3>
          {subtitle && (cover || single) && <p className={s.subtitle}>{subtitle}</p>}
          {single && <span className={s.read}>{t('post.open')}<Icon name="arrow-right" size={15} /></span>}
        </div>
      </Link>
      <button type="button" tabIndex={-1} className={s.tick} aria-label={`${t('author.select')}: ${title}`} onPointerDown={onPointerDown} onPointerEnter={onPointerEnter} onClick={onClick}><Tick state={picked ? 'on' : 'off'} size={20} /></button>
      <Star id={id} still={selecting} tabIndex={-1} className={s.star} />
    </div>
  );
});
