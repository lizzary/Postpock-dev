// Updating posts: fetched first, then looked at in the review window, and only then put in place.
import { useEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import { onDataEvent, syncActions, updateActions, useTasks } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { dismiss, toast, undoToast } from '../../components/feedback.jsx';
import { useTaskText } from '../tasks/TasksPanel.jsx';

// What has been asked for and was not seen to its end yet: [{ taskIds, posts }]. It outlives the window, which may be closed
// meanwhile and opened again.
let rounds = [], looking = false, news = null;       // news: the message that says that they are here
const subs = new Set();
const set = (next) => { rounds = next; for (const fn of subs) fn(); };
const subscribe = (fn) => { subs.add(fn); return () => subs.delete(fn); };
onDataEvent((topic) => { if (topic === 'reset') set([]); });
const isActive = (task) => task.state === 'running' || task.state === 'queued';
const keyOf = ({ authorId, remoteId }) => authorId + ':' + remoteId;

/**
 * The rounds and what has come of them: {
 *   posts: what was asked for, [{ key, authorId, remoteId, title }]
 *   running: the tasks that are still at it, fetching: the keys of their posts · ended: the other tasks
 *   problems: Map(key → reason) for what could not be fetched, or can't be seen on the platform any more
 * }
 */
export function useRounds() {
  const all = useSyncExternalStore(subscribe, () => rounds);
  const tasks = useTasks();
  return useMemo(() => {
    const ids = new Set(all.flatMap((r) => r.taskIds)), mine = tasks.filter((task) => ids.has(task.id));
    // the latest word about a post counts: it may have been fetched once more
    const posts = new Map(all.flatMap((r) => r.posts.map((p) => [p.key, p]))), problems = new Map(), fetching = new Set();
    for (const round of all) {
      for (const p of round.posts) problems.delete(p.key);
      for (const task of mine) if (round.taskIds.includes(task.id)) {
        for (const issue of task.issues ?? []) problems.set(keyOf(issue), issue.reason);
        if (isActive(task)) for (const p of round.posts) if (task.authors.some((a) => a.id === p.authorId)) fetching.add(p.key);
      }
    }
    return { posts: [...posts.values()], running: mine.filter(isActive), fetching, ended: mine.filter((task) => !isActive(task)), problems };
  }, [all, tasks]);
}
/** The window is open, so what comes of a round is seen there. Once it is closed, what has ended is done with. */
export function useLooking(open, busy) {
  const state = useRef(busy);
  state.current = busy;
  useEffect(() => {
    if (!open) return undefined;
    looking = true;
    dismiss(news);
    return () => { looking = false; if (!state.current) set([]); };
  }, [open]);
}

/** → { fetch(posts, { restore, more }), review() }. more: along with what is being fetched already */
export function useUpdating() {
  const t = useT();
  const { open } = useOverlays();
  const busy = useRef(false);
  return {
    review: (post) => open('updates', { first: post }),
    async fetch(posts, { restore, more } = {}) {
      if (busy.current || !posts.length) return false;
      busy.current = true;
      try {
        const { taskIds } = await syncActions.fetchUpdates(posts, { restore });
        if (!taskIds.length) { toast(t('sync.nothing'), { tone: 'warn' }); return false; }
        const round = { taskIds, posts: posts.map((p) => ({ key: keyOf(p), authorId: p.authorId, remoteId: p.remoteId, title: p.title })) };
        // it can be over at once, before the window is there: what came of it belongs in there all the same
        if (!more) { looking = true; open('updates'); }
        set(more ? [...rounds, round] : [round]);
        return true;
      } catch { return false; } // The HTTP client already announced the error.
      finally { busy.current = false; }
    },
  };
}

/** Says that what was asked for is here, if the window was closed meanwhile. For something that is always there. */
export function useUpdateNews() {
  const t = useT();
  const fmt = useFormat();
  const text = useTaskText();
  const { review } = useUpdating();
  const { posts, running, ended } = useRounds();
  const over = posts.length > 0 && !running.length && ended.length > 0;
  useEffect(() => {
    if (!over || looking) return;
    for (const task of ended) if (task.state === 'failed') toast(text.error(task), { tone: 'warn' });
    const sum = (key) => ended.reduce((n, task) => n + (task.result?.[key] ?? 0), 0), ready = sum('ready'), lost = sum('failed') + sum('hidden');
    if (ready) news = toast(t('updates.ready', { n: fmt.number(ready) }), { tone: 'ok', icon: 'changes', duration: 12_000, action: { label: t('updates.review'), onClick: () => review() } });
    else if (ended.some((task) => task.state === 'done')) toast(lost ? ended.map(text.result).join(' · ') : t('updates.same', { n: fmt.number(sum('unchanged')) }), { tone: lost ? 'warn' : 'ok', icon: lost ? undefined : 'check-circle' });
    // the window shows what could not be fetched as well, so that is kept for it
    if (!ready) set([]);
  }, [over]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** Putting updates in place, or keeping the posts as they are, which can be undone for a while. */
export function useDeciding() {
  const t = useT();
  const fmt = useFormat();
  const say = (key, updates) => (updates.length === 1 ? t(key, { name: updates[0].title }) : t(key + 'N', { n: fmt.number(updates.length) }));
  return {
    /** → the IDs of the posts that are up to date now, or null if that failed */
    async apply(updates) {
      const done = await updateActions.apply(updates).catch(() => null);
      if (!done) return null;
      const applied = updates.filter((u) => done.applied.includes(u.postId));
      if (applied.length) toast(say('updates.applied', applied), { tone: 'ok', icon: 'changes' });
      if (done.conflicts.length) toast(t('updates.conflicts', { n: fmt.number(done.conflicts.length) }), { tone: 'warn', duration: 9000 });
      return done.applied;
    },
    keep(updates) {
      const { undo, settle } = updateActions.decline(updates);
      undoToast(say('updates.kept', updates), { icon: 'shield', label: t('common.undo'), onUndo: undo, onDismiss: settle });
    },
  };
}

const KINDS = ['image', 'video', 'audio', 'attachment', 'cover'];
/**
 * What an update does to a post, in words. → {
 *   facts(difference): ['42 more characters', '1 more picture', …] · lost(difference): only what there would be less of
 * }
 */
export function useFacts() {
  const t = useT();
  const fmt = useFormat();
  const files = (counts, way) => KINDS.filter((kind) => counts[kind]).map((kind) => t(`updates.${way}.${kind}`, { n: fmt.number(counts[kind]) }));
  const amount = (name, n) => t(`updates.${n < 0 ? 'fewer' : 'more'}.${name}`, { n: fmt.number(Math.abs(n)) });
  const lost = (d) => [...files(d.removed, 'fewer'), ...(d.characters < 0 ? [amount('characters', d.characters)] : []), ...(d.links < 0 ? [amount('links', d.links)] : [])];
  return {
    lost,
    facts(d) {
      const list = [...lost(d), ...files(d.added, 'more'), ...files(d.replaced, 'other'), ...(d.characters > 0 ? [amount('characters', d.characters)] : []), ...(d.links > 0 ? [amount('links', d.links)] : [])];
      const fields = d.fields.filter((f) => (f === 'body' ? !list.length : f !== 'coverId' || !(d.replaced.cover || d.added.cover || d.removed.cover)));
      // somebody may have made the same change here in the meantime
      return list.length || fields.length ? [...list, ...fields.map((f) => t(`updates.fields.${f}`))] : [t('updates.nothing')];
    },
  };
}

