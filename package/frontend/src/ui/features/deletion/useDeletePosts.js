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
    const { deleted, undo } = await libraryActions.deletePosts(posts.map((p) => p.id));
    if (!deleted) { toast(t('post.notFound'), { tone: 'warn' }); return false; }
    const bringDrafts = putAway(posts.map((p) => draftKey(p.authorId, p.id)));
    const takeBack = async () => {
      const { ok } = await libraryActions.restorePosts(undo);
      if (!ok) { toast(t('common.undoLate'), { tone: 'warn' }); return; }
      bringDrafts();
      onBack?.();
    };
    const [{ title }] = posts;
    undoToast(posts.length === 1 && title ? t('deletion.done', { name: title }) : t('deletion.posts', { n: fmt.number(deleted) }), { icon: 'trash', label: t('common.undo'), onUndo: takeBack });
    return true;
  };
}
