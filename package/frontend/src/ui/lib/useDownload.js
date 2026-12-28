import { useT } from '../../i18n/index.jsx';
import { toast } from '../components/feedback.jsx';
import { download } from './files.js';

/** → (id of a file, or a list of files and posts): hand it to the browser to save, and say so if that does not work. */
export function useDownload() {
  const t = useT();
  return async (ids) => { if (!(await download([ids].flat()))) toast(t('common.downloadFailed'), { tone: 'warn' }); };
}
