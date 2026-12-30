// The lists of authors that the accounts follow and support: reading them again, and what they say about an author.
import { useEffect, useRef, useState } from 'react';
import { syncActions, useConnections } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { connectionError } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { IconButton } from '../../components/controls.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { useWithLibrary } from '../../components/library.jsx';
import s from './AuthorList.module.css';

/** Reads the list of one account again. account: see the scope in the sync API */
export function RefreshAuthors({ account }) {
  const t = useT();
  const fmt = useFormat();
  const progress = useConnections().find((c) => c.key === account.key)?.progress;
  const [asked, setAsked] = useState(false), busy = asked || progress?.kind === 'refresh';
  const read = async (e) => {
    e.stopPropagation();
    if (busy) return;
    setAsked(true);
    try { await syncActions.refreshAuthors(account); } finally { setAsked(false); }
  };
  return (
    <Tooltip label={<>{t(busy ? 'connections.steps.authors' : 'sync.refresh')}<br />{t('connections.authors', { n: fmt.number(busy ? progress?.authors ?? 0 : account.accountIds.length) })}</>}>
      <IconButton icon="refresh" size="sm" tip={false} label={`${t('sync.refresh')}: ${account.name}`} className={s.refresh} aria-busy={busy} onClick={read} />
    </Tooltip>
  );
}

/** Refresh runs in the connection manager. Compare IDs, not just account counts. */
export function useAuthorListNews(accounts, onRead) {
  const t = useT();
  const fmt = useFormat();
  const withLibrary = useWithLibrary();
  const before = useRef([]);
  useEffect(() => {
    const previous = before.current;
    before.current = accounts;
    for (const p of accounts) {
      const old = previous.find((x) => x.id === p.id);
      if (!old?.refreshing || p.refreshing || p.accountId !== old.accountId) continue;
      const platform = withLibrary(p.name, p.databaseId);
      if (p.error) {
        toast(t('sync.refreshFailed', { platform, why: connectionError(t, p.error, platform) }), { tone: 'warn' });
        continue;
      }
      const then = new Set(old.accountIds), now = new Set(p.accountIds);
      const added = p.accountIds.filter((id) => !then.has(id));
      const removed = old.accountIds.filter((id) => !now.has(id)).length;
      const what = [added.length && t('sync.listAdded', { n: fmt.number(added.length) }), removed && t('sync.listRemoved', { n: fmt.number(removed) })].filter(Boolean);
      toast(what.length ? t('sync.refreshed', { platform, what: what.join(t('stats.comma')) }) : t('sync.refreshedSame', { platform }), { tone: 'ok', icon: 'users' });
      onRead(p.id, new Set(added));
    }
  }, [accounts]); // eslint-disable-line react-hooks/exhaustive-deps
}

export function AuthorMark() {
  const t = useT();
  return <span className={s.mark} data-mark="new">{t('sync.newAuthor')}</span>;
}
