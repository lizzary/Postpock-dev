// The lists of authors that the accounts follow and support: reading them again, and what they say about an author.
import { useEffect, useRef, useState } from 'react';
import { syncActions, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { IconButton } from '../../components/controls.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { useTaskText } from '../tasks/TasksPanel.jsx';
import s from './AuthorList.module.css';

const isUnderWay = (x) => x.state === 'running' || x.state === 'queued';

/** Reads the list of one platform again. platform: see the scope in the sync API */
export function RefreshAuthors({ platform }) {
  const t = useT();
  const fmt = useFormat();
  const reading = useTasks().find((x) => x.type === 'author-list' && x.platformId === platform.id && isUnderWay(x));
  const [asked, setAsked] = useState(false), busy = asked || !!reading;       // it takes a moment until there is a task for it
  const read = async (e) => {
    e.stopPropagation();
    if (busy) return;
    setAsked(true);
    try { await syncActions.refreshAuthors(platform.id); } finally { setAsked(false); }
  };
  return (
    <Tooltip label={<>{t(busy ? 'connections.steps.authors' : 'sync.refresh')}<br />{busy ? t('home.authors', { n: fmt.number(reading?.processed ?? 0) }) : t('sync.refreshedAt', { date: fmt.relative(platform.list?.readAt) })}</>}>
      <IconButton icon="refresh" size="sm" tip={false} label={`${t('sync.refresh')}: ${platform.name}`} className={s.refresh} aria-busy={busy} onClick={read} />
    </Tooltip>
  );
}

/** Says what came of every reading that ends while the page is open. onRead(platformId, { added, unfollowed }) */
export function useAuthorListNews(platforms, onRead) {
  const t = useT();
  const fmt = useFormat();
  const tasks = useTasks();
  const { error } = useTaskText();
  const seen = useRef(new Set());                         // those that were under way when the page was open
  useEffect(() => {
    for (const task of tasks) {
      if (task.type !== 'author-list') continue;
      if (isUnderWay(task)) { seen.current.add(task.id); continue; }
      if (!seen.current.delete(task.id) || task.state === 'canceled') continue;
      const { platformId, result } = task, platform = platforms.find((p) => p.id === platformId)?.name ?? task.label;
      if (task.state === 'failed') { toast(t('sync.refreshFailed', { platform, why: error(task) }), { tone: 'warn' }); continue; }
      const { added, unfollowed } = result, what = [added && t('sync.listAdded', { n: fmt.number(added) }), unfollowed && t('sync.listUnfollowed', { n: fmt.number(unfollowed) })].filter(Boolean);
      toast(what.length ? t('sync.refreshed', { platform, what: what.join(t('stats.comma')) }) : t('sync.refreshedSame', { platform }), { tone: 'ok', icon: 'users' });
      onRead(platformId, result);
    }
  }, [tasks]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** What there is to say about an author beside the name: that the account does not follow them any more, or that they have just turned up on its list. */
export function AuthorMark({ author, platform }) {
  const t = useT();
  const fmt = useFormat();
  if (author.unfollowedAt) return <Tooltip label={t('author.unfollowedOn', { platform, date: fmt.relative(author.unfollowedAt) })}><span className={s.mark} data-mark="left">{t('author.unfollowed')}</span></Tooltip>;
  return author.isNew ? <span className={s.mark} data-mark="new">{t('sync.newAuthor')}</span> : null;
}
/** Is there anything to say? */
export const isMarked = (author) => !!author.unfollowedAt || author.isNew;
