import { libraryActions } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { toast, undoToast } from '../../components/feedback.jsx';
import { draftKey, putAway } from '../editors/useDraft.js';

/**
 * → (posts: [{ id, authorId, title }], onBack) => were they deleted
 * Nobody is asked before: the message that says so can undo it for a while. onBack(): they are there again
 */
export function useDeletePosts() {
  const t = useT();
  const fmt = useFormat();
  return async (posts, onBack) => {
    const result = await libraryActions.deletePosts(posts.map((p) => p.id)).catch(() => null);
    if (!result) return false;
    const { deleted, tokens, expiresAt } = result;
    if (!deleted) { toast(t('post.notFound'), { tone: 'warn' }); return false; }
    const gone = posts.slice(0, deleted);
    const authorId = gone[0].authorId;
    const restore = putAway(gone.map((p) => draftKey(authorId, p.id)));
    const takeBack = async () => {
      const ids = await libraryActions.restorePosts(tokens).catch(() => null);
      if (!ids) { restore.discard(); return; }
      restore(new Set(ids.map((id) => draftKey(authorId, id))));
      if (!ids.length) { toast(t('common.undoLate'), { tone: 'warn' }); return; }
      onBack?.();
    };
    // what is gone from its platform too can't be synced again: that is said along with it
    const [{ title }] = gone, done = t('deletion.posts', { n: fmt.number(deleted) });
    const only = gone.filter((p) => p.removedAt).length;
    const message = deleted === 1 && title ? t(only ? 'deletion.doneOnly' : 'deletion.done', { name: title }) : only ? t('deletion.postsOnly', { done, n: fmt.number(only) }) : done;
    undoToast(message, { icon: 'trash', label: t('common.undo'), onUndo: takeBack, onDismiss: restore.discard, lasts: Math.max(1, Date.parse(expiresAt) - Date.now()) });
    return deleted === posts.length;
  };
}
