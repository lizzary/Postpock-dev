import { useEffect } from 'react';
import { useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import s from './MissingModel.module.css';

/**
 * Why a way to search does not work: it has no index model. what: 'fuzzy' | 'image'. It goes as soon as there is one
 * (onArrived), and leads to where one can be chosen (onLeave: what else has to close for that).
 */
export function MissingModel({ what, className, onArrived, onClose, onLeave }) {
  const t = useT();
  const { open } = useOverlays();
  const { ready, models } = useIndexing();
  const kind = what === 'fuzzy' ? 'text' : 'image', here = !!ready[kind];
  useEffect(() => { if (here) onArrived(); }, [here, onArrived]);
  // one may be on its way already
  const arriving = models.find((m) => m.kind === kind && m.state === 'downloading');
  return (
    <p className={`${s.notice} ${className ?? ''}`} role="alert">
      <Icon name="alert" size={16} />
      <span>{t(what === 'fuzzy' ? 'search.fuzzyNeeds' : 'search.imageNeeds')}{arriving && ` ${t('search.onItsWay', { name: arriving.name })}`}</span>
      <button type="button" className={s.go} onClick={() => { onLeave?.(); open('index', { part: 'models' }); }}>{t('indexing.chooseModel')}</button>
      <button type="button" className={s.close} onClick={onClose} aria-label={t('common.close')}><Icon name="close" size={14} /></button>
    </p>
  );
}
