import { useRef, useState } from 'react';
import { libraryActions, useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { Popover } from '../../components/overlay.jsx';
import { showAlike, showInGallery } from '../../pages/gallery/ways.js';
import s from './MoreMenu.module.css';

/** The picture as a PNG, which is what other programs take from the clipboard. */
async function copyPicture(url) {
  const img = new Image();
  img.src = url;
  await img.decode();
  const canvas = Object.assign(document.createElement('canvas'), { width: img.naturalWidth, height: img.naturalHeight });
  canvas.getContext('2d').drawImage(img, 0, 0);
  await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Promise((done) => { canvas.toBlob(done, 'image/png'); }) })]);
}

/** What is needed now and then. strip: { on, toggle }, the other files, which have a button of their own where there is room · onAlike: given in the gallery, which searches on the spot */
export function MoreMenu({ item, strip, onAlike, onClose }) {
  const t = useT();
  const { ready } = useIndexing();
  const { open: openOverlay } = useOverlays();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const picture = item.kind === 'image', narrow = useNarrow();
  const alike = () => {
    if (!ready.image) { toast(t('search.imageNeeds'), { tone: 'warn', action: { label: t('indexing.chooseModel'), onClick: () => { onClose(); openOverlay('index', { part: 'models' }); } }, duration: 6000 }); return; }
    onClose();
    if (onAlike) onAlike(item); else showAlike(item);
  };
  const items = [
    narrow && strip && [strip.on ? 'strip' : 'strip-off', strip.on ? 'hideStrip' : 'showStrip', strip.toggle],
    ['arrow-up-right', 'toPost', () => navigate(paths.post(item.post.id))],
    !onAlike && ['gallery', 'inGallery', () => showInGallery(item)],
    picture && ['image-search', 'alike', alike],
    picture && navigator.clipboard?.write && ['copy', 'copy', () => copyPicture(item.url).then(() => toast(t('lightbox.copied'), { tone: 'ok', icon: 'copy' }), () => toast(t('lightbox.copyFailed'), { tone: 'warn' }))],
    ['external', 'openWith', async () => { await libraryActions.openFile(item.id); toast(t('post.opened'), { tone: 'ok', icon: 'file' }); }],
    ['reveal', 'reveal', async () => { await libraryActions.revealFile(item.id); toast(t('post.revealed'), { tone: 'ok', icon: 'folder-open' }); }],
  ].filter(Boolean);
  const onKey = (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const all = [...e.currentTarget.querySelectorAll('button')];
    all[(all.indexOf(document.activeElement) + step + all.length) % all.length].focus();
  };
  return (
    <>
      <IconButton ref={anchor} icon="more" tone="art" label={t('lightbox.more')} active={open || undefined} aria-expanded={open} aria-haspopup="menu" onClick={() => setOpen((v) => !v)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" label={t('lightbox.more')}>
        <ul className={s.menu} role="menu" onKeyDown={onKey}>
          {items.map(([icon, key, act], i) => <li key={key} role="none"><button type="button" role="menuitem" data-autofocus={i ? undefined : ''} onClick={() => { setOpen(false); act(); }}><Icon name={icon} size={17} />{t(`lightbox.${key}`)}</button></li>)}
        </ul>
      </Popover>
    </>
  );
}
