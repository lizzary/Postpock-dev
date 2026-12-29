import { useDataEvent } from '../../../bridge/index.js';
import { currentRoute, navigate, paths } from '../../../app/router.jsx';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { toast } from '../../components/feedback.jsx';
import { useFormat } from '../../lib/format.js';

/** How an import went that was started here: said when it is done, with the way to the posts, or to what could not be imported. */
export function useImportNews() {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  useDataEvent('importDone', ({ taskId, author, posts, failed }) => {
    const n = fmt.number(posts.length);
    if (failed) {
      toast(posts.length ? t('import.partly', { n, failed: fmt.number(failed) }) : t('import.failed', { n: fmt.number(failed) }),
        { tone: 'warn', duration: 9000, action: { label: t('connections.show'), onClick: () => open('importResult', { taskId }) } });
      return;
    }
    const { name, id } = currentRoute(), to = posts.length === 1 ? paths.post(posts[0]) : name === 'author' && id === author.id ? null : paths.author(author.id);
    toast(t('import.done', { n }), { tone: 'ok', icon: 'import', action: to && { label: t('common.open'), onClick: () => navigate(to) } });
  });
}
