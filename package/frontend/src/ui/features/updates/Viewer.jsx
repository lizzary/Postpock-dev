import { useEffect, useRef, useState } from 'react';
import { previewUrl } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { Portal, useEscape, useFocusTrap, usePresence } from '../../components/overlay.jsx';
import s from './Viewer.module.css';

/**
 * A picture or video of one of the versions, as large as the window allows. When one takes the place of another, both lie
 * exactly over each other, and a line that is dragged to and fro divides them.
 * files: { before, after }, one of them null if there is nothing to compare the other with; null while it is closed
 */
export function Viewer({ files, onClose }) {
  const t = useT();
  const fmt = useFormat();
  const layer = useRef(null);
  const shown = useKept(files, !files);
  const [at, setAt] = useState(50);
  useEffect(() => { if (files) setAt(50); }, [files]);
  const { mounted, state } = usePresence(!!files, 220);
  useEscape(!!files, onClose);
  useFocusTrap(layer, !!files && mounted);
  if (!mounted || !shown) return null;
  const { before, after } = shown, both = before && after, file = after ?? before;
  const ratio = file.width > 0 ? file.width / file.height : 1.5;
  const facts = (f) => [f.width > 0 && `${f.width} × ${f.height}`, fmt.bytes(f.size)].filter(Boolean).join(' · ');
  const picture = (f, side) => <img key={side} src={previewUrl(f.url, 1600)} alt={t(`updates.${side}`)} data-side={both ? side : undefined} draggable={false} />;
  return (
    <Portal>
      <div ref={layer} className={s.layer} data-state={state} role="dialog" aria-modal="true" aria-label={t(both ? 'updates.compare' : 'multimedia.view')} tabIndex={-1} onPointerDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
        <IconButton icon="close" tone="art" label={t('common.close')} onClick={onClose} className={s.close} />
        <div className={s.stage} style={{ '--ratio': ratio, '--at': `${at}%` }}>
          {file.kind === 'video' ? <video src={file.url} poster={file.poster} controls autoPlay />
            : both ? (
              <>
                {picture(before, 'current')}{picture(after, 'proposed')}
                <span className={s.line}><i><Icon name="chevron-left" size={14} /><Icon name="chevron-right" size={14} /></i></span>
                <input type="range" min="0" max="100" step="0.5" value={at} aria-label={t('updates.divide')} data-autofocus="" onChange={(e) => setAt(Number(e.target.value))} />
              </>
            ) : picture(file, after ? 'proposed' : 'current')}
        </div>
        <div className={s.facts}>
          {before && <p><b data-side="current">{t('updates.current')}</b><span className="num">{facts(before)}</span></p>}
          {after && <p><b data-side="proposed">{t('updates.proposed')}</b><span className="num">{facts(after)}</span></p>}
        </div>
      </div>
    </Portal>
  );
}
