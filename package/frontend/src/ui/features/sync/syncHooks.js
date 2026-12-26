import { useMemo } from 'react';
import { syncActions } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { toast } from '../../components/feedback.jsx';

export function useSyncSubmit() {
  const t = useT();
  return async (type, items) => {
    const res = await syncActions.submit(type, items);
    if (!res.accepted) { toast(t('sync.nothing'), { tone: 'warn' }); return false; }
    toast(t(type === 'sync' ? 'sync.submittedSync' : 'sync.submittedUpdate', { n: res.accepted }), { tone: 'ok', icon: type === 'sync' ? 'sync' : 'layers' });
    return true;
  };
}

export const STATUSES = ['unsynced', 'synced', 'updated', 'expired'];
/** The posts of a status that were modified here: a part of it that can be picked on its own. */
export const modifiedOf = (status) => `${status}+`;
/** Does a post belong to what is picked: 'all', a status, or the modified part of one? */
export const belongsTo = (filter) => (i) => filter === 'all' || filter === i.status || (!!i.modified && filter === modifiedOf(i.status));

/** How many posts there are of every status and of its modified part. */
export function useStatusCounts(lists) {
  return useMemo(() => {
    const c = Object.fromEntries(['all', ...STATUSES, ...STATUSES.map(modifiedOf)].map((k) => [k, 0]));
    for (const l of lists) for (const i of l.items) { c.all++; c[i.status]++; if (i.modified) c[modifiedOf(i.status)]++; }
    return c;
  }, [lists]);
}

/** → (modified) => what somebody has changed in a post, and when: "Changed title, text · 2 days ago" */
export function useChanged() {
  const t = useT();
  const fmt = useFormat();
  return ({ at, parts }) => t('sync.changed', { parts: parts.map((p) => t(`sync.parts.${p}`)).join(t('common.and')), date: fmt.relative(at) });
}
/** → (post) => its status in words, with what divides it further. */
export function useStatusName() {
  const t = useT();
  return ({ status, modified }) => t(modified ? `sync.substatuses.${status}` : `sync.statuses.${status}`);
}
