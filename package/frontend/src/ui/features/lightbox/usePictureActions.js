import { useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { toast } from '../../components/feedback.jsx';
import { showAlike } from '../../pages/multimedia/ways.js';

/** The picture as a PNG, which is what other programs take from the clipboard. */
async function copyPicture(url) {
  const img = new Image();
  img.src = url;
  await img.decode();
  const canvas = Object.assign(document.createElement('canvas'), { width: img.naturalWidth, height: img.naturalHeight });
  canvas.getContext('2d').drawImage(img, 0, 0);
  await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Promise((done) => { canvas.toBlob(done, 'image/png'); }) })]);
}

/**
 * What can be done with a picture anywhere.
 * copy(url), null where the browser does not allow it · alike({ url, name }, { leave, search }): look for others like it, in the
 * whole library, or the way `search` does it; leave(): called before going there
 */
export function usePictureActions() {
  const t = useT();
  const { ready } = useIndexing();
  const { open } = useOverlays();
  return {
    copy: navigator.clipboard?.write ? (url) => copyPicture(url).then(() => toast(t('lightbox.copied'), { tone: 'ok', icon: 'copy' }), () => toast(t('lightbox.copyFailed'), { tone: 'warn' })) : null,
    alike: (item, { leave, search = showAlike } = {}) => {
      if (!ready.image) { toast(t('search.imageNeeds'), { tone: 'warn', action: { label: t('indexing.chooseModel'), onClick: () => { leave?.(); open('index', { part: 'models' }); } }, duration: 6000 }); return; }
      leave?.();
      search(item);
    },
  };
}
