import { ViewTransition, useCallback, useEffect, useLayoutEffect, useRef, useState, useTransition } from 'react';
import { POSTS_QUERY, libraryActions, onDataEvent, useAuthor, useAuthorIndex, useAuthorView, usePosts, useTasks } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { Link, cameBack, leave, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { useGlide } from '../../lib/useGlide.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { stickTop } from '../../lib/stick.js';
import { useKept } from '../../lib/useKept.js';
import { isTouch, useNarrow } from '../../lib/useNarrow.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Segmented, Select, Tick } from '../../components/controls.jsx';
import { Empty, ProgressBar, StatusDot } from '../../components/feedback.jsx';
import { Avatar, Pagination, Picture } from '../../components/media.jsx';
import { Menu } from '../../components/Menu.jsx';
import { useEscape } from '../../components/overlay.jsx';
import { LibraryTag } from '../../components/library.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { SelectionBar } from '../../components/SelectionBar.jsx';
import { NotFound } from '../../layout/PageStates.jsx';
import { useDeletePosts } from '../../features/deletion/useDeletePosts.js';
import { KeepButton } from '../../features/favorites/KeepButton.jsx';
import { Star } from '../../features/favorites/Star.jsx';
import { useTaskText } from '../../features/tasks/TasksPanel.jsx';
import s from './AuthorPage.module.css';

const NONE = new Set();
const HEADINGS = 52;             // px of the posts' toolbar that are scrolled away on a phone: only its second row stays

/** The page of posts each author was left on; back / forward reopens it (a fresh visit starts at page 1). */
const lastPage = new Map();
onDataEvent((topic) => { if (topic === 'reset') lastPage.clear(); });
const TASK_ICON = { export: 'export', import: 'import', index: 'index' };

export function AuthorPage({ id }) {
  const t = useT();
  const { open } = useOverlays();
  const [deleting, setDeleting] = useState(false);
  const author = useKept(useAuthor(id), deleting);
  const banner = useRef(null);
  const [artHeight, setArtHeight] = useState(420);
  useLayoutEffect(() => {
    if (!banner.current) return undefined;
    const ro = new ResizeObserver(([e]) => setArtHeight(e.contentRect.height));
    ro.observe(banner.current);
    return () => ro.disconnect();
  }, [author]);
  usePageMeta(author
    ? { scope: 'author', authorId: id, platformId: author.platformId, databaseId: author.databaseId, overArt: true, artHeight, crumbs: [{ label: author.platform.name }, { label: author.name }] }
    : { scope: 'home', overArt: false, artHeight: 0 });
  if (!author) return <NotFound title={t('author.notFound')} />;

  const remove = () => open('delete', { author, onBusy: setDeleting, onDeleted: () => leave(paths.home()) });
  const menu = about({ type: 'author', here: true, author, platform: author.platform, remove, also: [[{ icon: 'plus', label: t('author.addPost'), onClick: () => open('addPost', { authorId: id }) }, { icon: 'import', label: t('import.title'), onClick: () => open('import', { author }) }]] });
  return (
    <div className={s.page} {...menu}>
      <div ref={banner} className={s.banner}>
        <ViewTransition name={`author-art-${id}`} share="morph">
          <Picture src={author.banner} className={s.bannerImg} eager />
        </ViewTransition>
        <div className={s.bannerShade} />
      </div>
      <Profile author={author} onRemove={remove} />
      <ActiveTasks authorId={id} />
      <Posts author={author} deleting={deleting} />
    </div>
  );
}

function Profile({ author, onRemove }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const [more, setMore] = useState(false);
  const p = author.platform;
  const index = useAuthorIndex(author.id);
  const unindexed = index.settled ? index.data.unindexed : 0;
  return (
    <section className={s.profile}>
      <Avatar src={author.avatar} name={author.name} size={useNarrow() ? 92 : 124} ring className={s.avatar} />
      <div className={s.identity}>
        <div className={s.nameRow}>
          <h1 className={s.name}>{author.name}</h1>
          <span className={s.manage}>
            <Button variant="secondary" size="sm" icon="edit" onClick={() => open('newAuthor', { author })}>{t('author.editProfile')}</Button>
            <IconButton icon="trash" size="sm" label={t('deletion.author')} className={s.delete} onClick={onRemove} />
          </span>
        </div>
        <div className={s.platformRow}>
          <a className={s.platform} href={author.url || p.site} target="_blank" rel="noreferrer" title={t('author.openOn', { platform: p.name })}>
            <PlatformMark platform={p} size={20} />
            <span>{p.name}</span>
            {author.handle && <span className={s.handle}>{author.handle}</span>}
            <Icon name="arrow-up-right" size={14} className={s.out} />
          </a>
          {p.kind === 'builtin' && (
            <span className={s.conn} data-status={p.connection}><StatusDot status={p.connection} />{t(`status.${p.connection}`)}</span>
          )}
          <LibraryTag id={author.databaseId} className={s.library} />
        </div>
        {author.bio && (
          <p className={`${s.bio} ${more ? '' : 'clamp-3'}`} onClick={() => setMore((m) => !m)}>{author.bio}</p>
        )}
        {(author.stats.checkedAt || author.stats.unsynced > 0 || unindexed > 0) && (
          <div className={s.syncLine}>
            {author.stats.checkedAt && <span><Icon name="clock" size={14} />{t('author.checkedAt', { date: fmt.relative(author.stats.checkedAt) })}</span>}
            {author.stats.unsynced > 0 && (
              <button type="button" className={s.unsynced} onClick={() => open('sync', { scope: 'author', authorId: author.id })}>
                {t('author.unsynced', { n: author.stats.unsynced })}<Icon name="arrow-right" size={14} />
              </button>
            )}
            {unindexed > 0 && (
              <button type="button" className={s.unsynced} onClick={() => open('index', { authorId: author.id, filter: 'none' })}>
                {t('author.unindexed', { n: unindexed })}<Icon name="arrow-right" size={14} />
              </button>
            )}
          </div>
        )}
      </div>
      <div className={s.stats}>
        <dl>
          <div><dd className="num">{fmt.number(author.postCount)}</dd><dt>{t('author.statPosts')}</dt></div>
          <div><dd className="num">{fmt.number(author.stats.files)}</dd><dt>{t('author.statFiles')}</dt></div>
          <div><dd className="num">{fmt.bytes(author.stats.bytes)}</dd><dt>{t('author.statSize')}</dt></div>
        </dl>
        {author.stats.files > 0 && <Link to={paths.stats({ authorId: author.id })} className={s.toStats}><Icon name="stats" size={15} />{t('stats.open')}<Icon name="arrow-right" size={14} /></Link>}
      </div>
    </section>
  );
}

/** Work in progress for this author, right under the profile. */
function ActiveTasks({ authorId }) {
  const t = useT();
  const fmt = useFormat();
  const text = useTaskText();
  const tasks = useTasks().filter((x) => (x.state === 'running' || x.state === 'queued') && x.authors.some((a) => a.id === authorId));
  if (!tasks.length) return null;
  return (
    <div className={s.tasks}>
      {tasks.map((task) => (
        <div key={task.id} className={s.task} data-state={task.state} data-type={task.type}>
          <Icon name={TASK_ICON[task.type] ?? 'sync'} size={16} className={s.taskIcon} />
          <span className={s.taskName}>{t(`tasks.types.${task.type}`)}</span>
          <span className={s.taskStage}>{text.stage(task)}</span>
          {task.state === 'running' && task.total > 0 && task.stage !== 'connecting' && <span className={`${s.taskCount} num`}>{fmt.number(task.processed)} / {fmt.number(task.total)}</span>}
          <ProgressBar value={task.processed} max={task.total || 1} indeterminate={task.state === 'queued' || task.stage === 'connecting' || task.stage === 'loading-model'} className={s.taskBar} />
          {task.authors.length > 1 && <span className={s.taskScope}>{text.scope(task)}</span>}
        </div>
      ))}
    </div>
  );
}

function Posts({ author, deleting }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const narrow = useNarrow();
  const [view, setView] = useAuthorView(author.id);
  const [page, setPageState] = useState(() => {
    if (!cameBack()) lastPage.delete(author.id);      // a fresh visit starts over
    return lastPage.get(author.id) ?? 1;
  });
  const setPage = (p) => { lastPage.set(author.id, p); setPageState(p); };
  const [pending, startTransition] = useTransition();
  // back from a post the cards are simply there, so its cover can settle into its card; a new page still deals them in
  const [quiet, setQuiet] = useState(cameBack);
  const sentinel = useRef(null);
  const [stuck, setStuck] = useState(false);
  useLayoutEffect(() => {
    const io = new IntersectionObserver(([e]) => setStuck(!e.isIntersecting), { rootMargin: `${(narrow ? HEADINGS : 0) - stickTop() - 1}px 0px 0px 0px` });
    io.observe(sentinel.current);
    return () => io.disconnect();
  }, [narrow]);
  const sort = view?.sort ?? POSTS_QUERY.sort;
  const columns = view?.columns ?? 2;
  const data = useKept(usePosts(author.id, { ...POSTS_QUERY, page, sort }), deleting);
  useEffect(() => {
    if (page > data.pageCount) { lastPage.set(author.id, data.pageCount); setPageState(data.pageCount); }
  }, [page, data.pageCount, author.id]);

  // ---------------------------------------------------------------- choosing posts, and deleting them
  const [picked, setPicked] = useState(NONE);
  const [choosing, setChoosing] = useState(false);
  const selecting = choosing || picked.size > 0;
  const setMany = useCallback((ids, to) => setPicked((cur) => { const next = new Set(cur); for (const id of ids) (to ? next.add(id) : next.delete(id)); return next; }), []);
  const stopSelecting = useCallback(() => { setPicked(NONE); setChoosing(false); }, []);
  const pick = useRowPicking({ order: data.items.map((p) => p.id), isOn: (id) => picked.has(id), set: setMany });
  useEscape(selecting, stopSelecting);
  const deletePosts = useDeletePosts();
  const grid = useRef(null);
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

  const go = (p) => {
    startTransition(() => { setPage(p); setQuiet(false); });
    const top = sentinel.current.getBoundingClientRect().top + window.scrollY - stickTop() - 26;
    if (window.scrollY > top) window.scrollTo({ top, behavior: 'smooth' });
  };
  /** With several chosen it is about all of them. */
  const subject = (post) => (picked.size > 1 && picked.has(post.id)
    ? { type: 'several', ids: [...picked], looks: data.items.filter((p) => picked.has(p.id)).map((p) => p.cover?.url).filter(Boolean), also: [[{ icon: 'trash', label: t('common.delete'), danger: true, onClick: () => remove(picked) }]] }
    : { type: 'post', post: { id: post.id, title: post.title, cover: post.cover?.url ?? null, publishedAt: post.publishedAt }, author, also: [[{ icon: 'select', label: t('multimedia.select'), onClick: () => setMany([post.id], true) }], [{ icon: 'trash', label: t('deletion.post'), danger: true, onClick: () => remove([post.id]) }]] });
  const add = () => open('addPost', { authorId: author.id }), bringIn = () => open('import', { author });
  const sortOptions = ['published-desc', 'published-asc', 'archived-desc', 'title'].map((v) => ({ value: v, label: t(`author.sort.${v}`) }));

  return (
    <section ref={scrollsUnlessHeld} className={s.posts}>
      <div ref={sentinel} aria-hidden="true" />
      <header className={`${s.toolbar} ${stuck ? s.stuck : ''}`}>
        <div className={s.views}>
          <h2 className={s.postsTitle}>{t('author.posts')}<span className={`${s.count} num`}>{data.total}</span></h2>
          {author.stats.media > 0 && <Link to={paths.multimedia({ authorId: author.id })} className={s.toMultimedia}><Icon name="multimedia" size={20} />{t('multimedia.title')}<span className={`${s.count} num`}>{author.stats.media}</span></Link>}
        </div>
        <div className={s.tools}>
          <Select size="sm" icon="sort" className={s.sort} value={sort} options={sortOptions} label={t('author.sort.label')} onChange={(v) => { setView({ sort: v }); startTransition(() => { setPage(1); setQuiet(false); }); }} />
          <Segmented size="sm" iconOnly label={t('author.layout.label')} value={columns} onChange={(v) => setView({ columns: v })}
            options={[{ value: 1, label: t('author.layout.single'), icon: 'cols-1' }, { value: 2, label: t('author.layout.double'), icon: 'cols-2' }]} />
          {data.total > 0 && <IconButton icon="select" size="sm" label={t('author.select')} active={selecting} onClick={() => (selecting ? stopSelecting() : setChoosing(true))} />}
          {narrow ? <Menu icon="plus" size="sm" headed label={t('author.addPost')} className={s.add} items={[{ icon: 'edit', label: t('author.addPost'), onClick: add }, { icon: 'import', label: t('import.title'), onClick: bringIn }]} /> : (
            <>
              <Button size="sm" icon="import" onClick={bringIn}>{t('import.action')}</Button>
              <Button variant="primary" size="sm" icon="plus" onClick={add}>{t('author.addPost')}</Button>
            </>
          )}
        </div>
      </header>

      {data.total === 0
        ? <Empty title={t('author.emptyTitle')} action={<>
            <Button icon="sync" onClick={() => open('sync', { scope: 'author', authorId: author.id })}>{t('bar.sync')}</Button>
            <Button icon="import" onClick={bringIn}>{t('import.action')}</Button>
            <Button variant="primary" icon="plus" onClick={add}>{t('author.addPost')}</Button>
          </>}>{t('author.emptyBody')}</Empty>
        : (
          <div ref={grid} className={`${s.grid} ${columns === 1 ? s.single : s.double} ${pending ? s.pending : ''}`} key={`${page}-${sort}`} data-quiet={quiet} data-selecting={selecting}>
            {data.items.map((post, i) => <PostCard key={post.id} post={post} index={i} single={columns === 1} picked={picked.has(post.id)} going={going.has(post.id)} selecting={selecting} pick={pick(post.id)} subject={subject} />)}
          </div>
        )}
      <SelectionBar count={picked.size} says={(n) => t('sync.selected', { n: fmt.number(n) })} label={t('author.select')} onDone={stopSelecting}
        all={picked.size < data.total && { label: t('author.selectAll', { n: fmt.number(data.total) }), onClick: () => libraryActions.postIds(author.id).then((ids) => setMany(ids, true), () => {}) }}>
        <KeepButton ids={picked} onDone={stopSelecting} />
        <Button variant="ghost" size="sm" icon="trash" className={s.deleteChosen} onClick={() => remove(picked)}>{t('common.delete')}</Button>
      </SelectionBar>

      <div className={s.pager}>
        <Pagination page={data.page} pageCount={data.pageCount} onChange={go} labels={{ nav: t('common.pages'), prev: t('common.prev'), next: t('common.next') }} />
      </div>
    </section>
  );
}

/**
 * pick: the handlers that choose it (see useRowPicking) · subject(post): what its menu is about. While posts are chosen the whole card does that, instead of opening
 * the post. With a finger it begins by resting on a card.
 */
function PostCard({ post, index, single, picked, going, selecting, pick, subject }) {
  const t = useT();
  const fmt = useFormat();
  const c = post.counts, { onPointerDown, onPointerEnter, onClick, onKeyDown } = pick;
  const choose = !selecting ? { onPointerDown: (e) => { if (e.pointerType === 'touch') onPointerDown(e); } } : { onPointerDown, onPointerEnter, onKeyDown, onClick: (e) => { e.preventDefault(); onClick(e); }, role: 'checkbox', 'aria-checked': picked, 'aria-label': post.title };
  return (
    <div className={s.item} data-post={post.id} data-pick={post.id} data-picked={picked} data-going={going} data-keeps="" style={{ '--i': index }} inert={going} {...about(() => subject(post))}>
      <Link to={paths.post(post.id)} className={s.card} draggable={!selecting && !isTouch()} {...choose}>
        <div className={s.coverWrap}>
          <ViewTransition name={`post-art-${post.id}`} share="morph">
            <Picture src={post.cover?.url} className={s.cover} />
          </ViewTransition>
          <span className={s.badges}>
            {c.images > 0 && <span><Icon name="image" size={13} />{c.images}</span>}
            {c.videos > 0 && <span><Icon name="video" size={13} />{c.videos}</span>}
            {c.audio > 0 && <span><Icon name="audio" size={13} />{c.audio}</span>}
            {c.files > 0 && <span><Icon name="file" size={13} />{c.files}</span>}
          </span>
        </div>
        <div className={s.cardBody}>
          <span className={s.dates}>
            <time className={s.date} dateTime={post.publishedAt}>{fmt.date(post.publishedAt.slice(0, 10))}</time>
            {post.hidden && <span className={s.only}><Icon name="cloud-off" size={14} />{t('post.only')}</span>}
          </span>
          <h3 className={s.title}>{post.title}</h3>
          {post.subtitle && <p className={`${s.subtitle} ${single ? 'clamp-3' : 'clamp-2'}`}>{post.subtitle}</p>}
          {single && <span className={s.read}>{t('post.open')}<Icon name="arrow-right" size={15} /></span>}
        </div>
      </Link>
      <button type="button" tabIndex={-1} className={s.tick} aria-label={`${t('author.select')}: ${post.title}`} onPointerDown={onPointerDown} onPointerEnter={onPointerEnter} onClick={onClick}><Tick state={picked ? 'on' : 'off'} size={20} /></button>
      <Star id={post.id} still={selecting} tabIndex={-1} className={s.star} />
    </div>
  );
}
