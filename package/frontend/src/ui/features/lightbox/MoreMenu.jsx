import { useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useNarrow } from '../../lib/useNarrow.js';
import { toast } from '../../components/feedback.jsx';
import { Menu } from '../../components/Menu.jsx';
import { showAlike, showInMultimedia } from '../../pages/multimedia/ways.js';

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
 * What is needed now and then. strip: { on, toggle }, the other files, and full: { on, toggle }, the whole screen, have buttons
 * of their own where there is room · onPost: to the post it is from · onAlike: given on the multimedia page, which searches on the spot
 */
export function MoreMenu({ item, strip, full, onPost, onAlike, onClose }) {
  const t = useT();
  const { ready } = useIndexing();
  const { open: openOverlay } = useOverlays();
  const picture = item.kind === 'image', narrow = useNarrow();
  const alike = () => {
    if (!ready.image) { toast(t('search.imageNeeds'), { tone: 'warn', action: { label: t('indexing.chooseModel'), onClick: () => { onClose(); openOverlay('index', { part: 'models' }); } }, duration: 6000 }); return; }
    onClose();
    if (onAlike) onAlike(item); else showAlike(item);
  };
  const copy = () => copyPicture(item.url).then(() => toast(t('lightbox.copied'), { tone: 'ok', icon: 'copy' }), () => toast(t('lightbox.copyFailed'), { tone: 'warn' }));
  return (
    <Menu tone="art" label={t('lightbox.more')} headed items={[
      narrow && strip && { icon: strip.on ? 'strip' : 'strip-off', label: t(strip.on ? 'lightbox.hideStrip' : 'lightbox.showStrip'), onClick: strip.toggle },
      narrow && document.fullscreenEnabled && { icon: full.on ? 'shrink' : 'expand', label: t(full.on ? 'lightbox.leaveFullscreen' : 'lightbox.fullscreen'), onClick: full.toggle },
      { icon: 'arrow-up-right', label: t('lightbox.toPost'), onClick: onPost },
      !onAlike && { icon: 'multimedia', label: t('lightbox.inMultimedia'), onClick: () => showInMultimedia(item) },
      picture && { icon: 'image-search', label: t('lightbox.alike'), onClick: alike },
      picture && navigator.clipboard?.write && { icon: 'copy', label: t('lightbox.copy'), onClick: copy },
    ]} />
  );
}
