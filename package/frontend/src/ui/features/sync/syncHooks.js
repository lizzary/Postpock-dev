import { useEffect, useMemo, useState } from 'react';
import { syncActions } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { toast, undoToast } from '../../components/feedback.jsx';

const ref = ({ authorId, remoteId }) => ({ authorId, remoteId });

export function useSyncSubmit() {
  const t = useT();
  return async (type, items) => {
    const res = await syncActions.submit(type, items);
    if (!res.accepted) { toast(t('sync.nothing'), { tone: 'warn' }); return false; }
    toast(t(type === 'sync' ? 'sync.submittedSync' : 'sync.submittedUpdate', { n: res.accepted }), { tone: 'ok', icon: type === 'sync' ? 'sync' : 'layers' });
    return true;
  };
}

/** How a post can stand in the list: the statuses of the sync API, and 'ignored', which goes before whichever of them it has. */
export const STATUSES = ['unsynced', 'synced', 'updated', 'only', 'expired', 'ignored'];
/** Those that are only listed when there are any. */
export const NOW_AND_THEN = new Set(['only', 'ignored']);
/** The posts of a status that were modified here: a part of it that can be picked on its own. */
export const modifiedOf = (status) => `${status}+`;
/** Does a post belong to what is picked: 'all', a status, or the modified part of one? */
export const belongsTo = (filter) => (i) => filter === 'all' || filter === i.status || (!!i.modified && filter === modifiedOf(i.status));

/** What can be done with a post: syncing it (over what was changed here, which is asked about first), comparing it with the platform, or never listing it as not synced. */
export const canSync = (i) => i.status === 'unsynced' || i.status === 'updated' || (i.status === 'synced' && !!i.modified);
export const canUpdate = (i) => i.status === 'synced' || i.status === 'updated';
export const canIgnore = (i) => i.status === 'unsynced' || i.status === 'expired';

/** How many posts there are of every status and of its modified part. */
export function useStatusCounts(lists) {
  return useMemo(() => {
    const c = Object.fromEntries(['all', ...STATUSES, ...STATUSES.map(modifiedOf)].map((k) => [k, 0]));
    for (const l of lists) for (const i of l.items) { c.all++; c[i.status]++; if (i.modified) c[modifiedOf(i.status)]++; }
    return c;
  }, [lists]);
}

const NOTHING = new Map();
/**
 * The checklists as they are shown, where 'ignored' is a status like the others, and ignoring posts, which shows at once: until the lists that are read
 * know of it, they are told here. onChange(items, on): before anything moves
 * → { lists, ignore(items, on) }. It says what was done, and can be undone.
 */
export function useIgnoring(read, onChange) {
  const t = useT();
  const fmt = useFormat();
  const [told, setTold] = useState(NOTHING);              // key of a post → is it ignored
  const lists = useMemo(() => read.map((l) => ({ ...l, items: l.items.map((i) => { const ignored = told.get(i.key) ?? i.ignored; return ignored ? { ...i, ignored, status: 'ignored' } : i.ignored ? { ...i, ignored } : i; }) })), [read, told]);
  useEffect(() => {
    if (!told.size) return;
    const known = new Map(read.flatMap((l) => l.items.map((i) => [i.key, i.ignored]))), left = [...told].filter(([key, on]) => known.has(key) && known.get(key) !== on);
    if (left.length < told.size) setTold(left.length ? new Map(left) : NOTHING);
  }, [read, told]);
  const tell = async (items, on) => {
    onChange(items, on);
    setTold((cur) => new Map([...cur, ...items.map((i) => [i.key, on])]));
    const forget = () => setTold((cur) => new Map([...cur].filter(([key]) => !items.some((i) => i.key === key))));
    // nothing came of it for some of them: then it is as the lists say
    try { if ((await syncActions.ignore(items.map(ref), on)).changed < items.length) forget(); } catch { forget(); }
  };
  const ignore = (items, on) => {
    tell(items, on);
    const [{ title }] = items, one = items.length === 1, says = on ? t(one ? 'sync.ignored' : 'sync.ignoredN', { name: title, n: fmt.number(items.length) }) : t(one ? 'sync.heeded' : 'sync.heededN', { name: title, n: fmt.number(items.length) });
    undoToast(says, { icon: on ? 'eye-off' : 'eye', label: t('common.undo'), onUndo: () => tell(items, !on) });
  };
  return { lists, ignore };
}

/** → (modified) => what somebody has changed in a post, and when: "Changed title, text · 2 days ago" */
export function useChanged() {
  const t = useT();
  const fmt = useFormat();
  return ({ at, parts }) => t('sync.changed', { parts: parts.map((p) => t(`sync.parts.${p}`)).join(t('common.and')), date: fmt.relative(at) });
}
/** → (post) => how it stands in words, with what divides that further. */
export function useStatusName() {
  const t = useT();
  return ({ status, modified }) => t(modified ? `sync.substatuses.${status}` : `sync.statuses.${status}`);
}
