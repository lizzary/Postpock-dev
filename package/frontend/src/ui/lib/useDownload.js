import { useT } from '../../i18n/index.jsx';
import { toast } from '../components/feedback.jsx';
import { download } from './files.js';

/** → (file id): hand a file to the browser to save, and say so if that does not work. */
export function useDownload() {
  const t = useT();
  return async (id) => { if (!(await download([id]))) toast(t('common.downloadFailed'), { tone: 'warn' }); };
}
