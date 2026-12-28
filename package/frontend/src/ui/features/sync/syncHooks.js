import { useEffect, useMemo, useRef, useState } from 'react';
import { syncActions, usePendingIgnores, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { toast, undoToast } from '../../components/feedback.jsx';
import { useTaskText } from '../tasks/TasksPanel.jsx';

export function useSyncSubmit() {
  const t = useT();
  const busy = useRef(false);
  const tasks = useTasks();
  const text = useTaskText();
  const [watching, setWatching] = useState([]);
  useEffect(() => {
    if (!watching.length) return;
    const finished = tasks.filter((task) => watching.includes(task.id) && !['running', 'queued'].includes(task.state));
    if (!finished.length) return;
    for (const task of finished) {
      if (task.state === 'failed') toast(text.error(task), { tone: 'warn' });
      else if (task.result?.failed || task.result?.kept) toast(text.result(task), { tone: 'warn' });
    }
    setWatching((ids) => ids.filter((id) => !finished.some((task) => task.id === id)));
  }, [tasks, watching, text]);
  return async (type, items) => {
    if (busy.current || !items.length) return false;
    busy.current = true;
    try {
      const { taskIds } = await syncActions.submit(type, items);
      if (!taskIds.length) { toast(t('sync.nothing'), { tone: 'warn' }); return false; }
      setWatching((ids) => [...ids, ...taskIds]);
      toast(t(type === 'sync' ? 'sync.submittedSync' : 'sync.submittedUpdate', { n: items.length }), { tone: 'ok', icon: type === 'sync' ? 'sync' : 'layers' });
      return true;
    } catch { return false; } // The HTTP client already announced the error.
    finally { busy.current = false; }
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
export const canSync = (i) => !i.hidden && (i.status === 'unsynced' || i.status === 'updated' || (i.status === 'synced' && !!i.modified));
export const canUpdate = (i) => !!i.postId;
export const canIgnore = (i) => i.status === 'unsynced' || i.status === 'expired';

/** How many posts there are of every status and of its modified part. */
export function useStatusCounts(lists) {
  return useMemo(() => {
    const c = Object.fromEntries(['all', ...STATUSES, ...STATUSES.map(modifiedOf)].map((k) => [k, 0]));
    for (const l of lists) for (const i of l.items) { c.all++; c[i.status]++; if (i.modified) c[modifiedOf(i.status)]++; }
    return c;
  }, [lists]);
}

// Ignoring does not replace the underlying availability or reason. A newly
// saved post always wins over an outstanding click on an older checklist.
export function useIgnoring(read, onChange) {
  const t = useT();
  const fmt = useFormat();
  const pending = usePendingIgnores();
  const lists = useMemo(() => read.map((l) => ({
    ...l, items: l.items.map((i) => {
      const ignored = !i.postId && (pending.get(i.key)?.ignored ?? i.ignored);
      const status = ignored ? 'ignored' : i.hidden ? 'only' : i.status === 'unavailable' ? 'expired' : i.status;
      return ignored === i.ignored && status === i.status ? i : { ...i, ignored, status };
    }),
  })), [read, pending]);
  const ignore = async (items, on) => {
    onChange(items, on);
    const saved = await syncActions.ignore(items, on).catch(() => null);
    if (!saved) return; // Reset or HTTP error, which the client announces.
    const { changed, undo } = saved;
    if (!changed.length) { toast(t('sync.nothing'), { tone: 'warn' }); return; }
    const key = on ? 'sync.ignored' : 'sync.heeded';
    const message = changed.length === 1 ? t(key, { name: changed[0].title }) : t(key + 'N', { n: fmt.number(changed.length) });
    undoToast(message, {
      icon: on ? 'eye-off' : 'eye', label: t('common.undo'),
      onUndo: () => { onChange(changed, !on); undo().catch(() => {}); },
    });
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
  return ({ status, modified, reason }) => {
    const name = t(modified ? `sync.substatuses.${status}` : `sync.statuses.${status}`);
    return reason ? name + ' · ' + t(`sync.reasons.${reason}`) : name;
  };
}
