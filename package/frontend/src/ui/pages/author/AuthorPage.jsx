import { ViewTransition, useLayoutEffect, useRef, useState } from 'react';
import { useAuthor, useAuthorIndex, useTasks } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { Link, leave, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { ProgressBar, StatusDot } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { NotFound } from '../../layout/PageStates.jsx';
import { useTaskText } from '../../features/tasks/TasksPanel.jsx';
import { Posts } from './Posts.jsx';
import s from './AuthorPage.module.css';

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
    ? { scope: 'author', authorId: id, platformId: author.platformId, overArt: true, artHeight, crumbs: [{ label: author.platform.name }, { label: author.name }] }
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
          <DatabaseTag id={author.databaseId} className={s.database} />
        </div>
        {author.bio && (
          <p className={`${s.bio} ${more ? '' : 'clamp-3'}`} onClick={() => setMore((m) => !m)}>{author.bio}</p>
        )}
        {(author.stats.fetchedAt || author.stats.unsynced > 0 || unindexed > 0) && (
          <div className={s.syncLine}>
            {author.stats.fetchedAt && <span><Icon name="clock" size={14} />{t('author.fetchedAt', { date: fmt.relative(author.stats.fetchedAt) })}</span>}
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
