import { useT } from '../../../i18n/index.jsx';
import { useNarrow } from '../../lib/useNarrow.js';
import { Menu } from '../../components/Menu.jsx';
import { showInMultimedia } from '../../pages/multimedia/ways.js';
import { usePictureActions } from './usePictureActions.js';

/**
 * What is needed now and then. strip: { on, toggle }, the other files, and full: { on, toggle }, the whole screen, have buttons
 * of their own where there is room · onPost: to the post it is from · onAlike: given on the multimedia page, which searches on the spot
 */
export function MoreMenu({ item, strip, full, onPost, onAlike, onClose }) {
  const t = useT();
  const { copy, alike } = usePictureActions();
  const picture = item.kind === 'image', narrow = useNarrow();
  return (
    <Menu tone="art" label={t('lightbox.more')} headed items={[
      narrow && strip && { icon: strip.on ? 'strip' : 'strip-off', label: t(strip.on ? 'lightbox.hideStrip' : 'lightbox.showStrip'), onClick: strip.toggle },
      narrow && document.fullscreenEnabled && { icon: full.on ? 'shrink' : 'expand', label: t(full.on ? 'lightbox.leaveFullscreen' : 'lightbox.fullscreen'), onClick: full.toggle },
      { icon: 'arrow-up-right', label: t('lightbox.toPost'), onClick: onPost },
      !onAlike && { icon: 'multimedia', label: t('lightbox.inMultimedia'), onClick: () => showInMultimedia(item) },
      picture && { icon: 'image-search', label: t('lightbox.alike'), onClick: () => alike(item, { leave: onClose, search: onAlike }) },
      picture && copy && { icon: 'copy', label: t('lightbox.copy'), onClick: () => copy(item.url) },
    ]} />
  );
}
