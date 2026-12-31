import { useRef, useState } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Chip, Switch } from '../../components/controls.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import s from './AddOptions.module.css';

export const WHAT = [['text', 'text'], ['image', 'image'], ['files', 'file']];

/** What to index when posts arrive. where: 'onSync' | 'onCreate' (see settings in the indexing API) */
export function AddOptions({ where }) {
  const t = useT();
  const want = useIndexing().settings[where];
  return (
    <span className={s.options} role="group" aria-label={t(`indexing.add.${where}`)}>
      {WHAT.map(([k, icon]) => (
        <Tooltip key={k} label={t(`indexing.add.tips.${k}`)}>
          <Chip icon={icon} selected={want[k]} disabled={!want.enabled} onClick={() => indexActions.updateSettings({ [where]: { [k]: !want[k] } })}>{t(`indexing.add.${k}`)}</Chip>
        </Tooltip>
      ))}
    </span>
  );
}
export function AddSwitch({ where }) {
  const t = useT();
  const { enabled } = useIndexing().settings[where];
  return <Switch checked={enabled} label={t(`indexing.add.${where}`)} onChange={(on) => indexActions.updateSettings({ [where]: { enabled: on } })} />;
}
/** Why some of what is asked for will not be done: 'text' | 'image' have no working model, 'files': images and videos are files of the post, which are left out */
export function useMissingModels(...places) {
  const { settings, ready } = useIndexing(), asks = (test) => places.some((w) => settings[w].enabled && test(settings[w]));
  return [...['text', 'image'].filter((k) => !ready[k] && asks((want) => want[k])), ...(asks((want) => want.image && !want.files) ? ['files'] : [])];
}
export function MissingModels({ kinds, onModels }) {
  const t = useT();
  return kinds.map((k) => (
    <p key={k} className={s.missing}><Icon name="alert" size={14} /><span>{t(`indexing.add.missing.${k}`)}</span>{k !== 'files' && <button type="button" onClick={() => onModels(k)}>{t('indexing.chooseModel')}</button>}</p>
  ));
}

/** The same choice in the place where posts are synced or written: one quiet button that says what will happen. short: there is no room to say it */
export function AddOptionsButton({ where, placement = 'top-end', short }) {
  const t = useT();
  const { open: openOverlay } = useOverlays();
  const want = useIndexing().settings[where];
  const missing = useMissingModels(where);
  const [open, setOpen] = useState(false);
  const btn = useRef(null);
  const chosen = WHAT.filter(([k]) => want[k]).map(([k]) => t(`indexing.add.short.${k}`));
  const says = want.enabled && chosen.length ? t('indexing.add.does', { what: chosen.join(t('common.and')) }) : t('indexing.add.doesNot');
  return (
    <>
      <button ref={btn} type="button" className={s.button} data-on={want.enabled && chosen.length > 0} data-short={short} aria-expanded={open} aria-label={`${t(`indexing.add.${where}`)}: ${says}`} onClick={() => setOpen((v) => !v)}>
        <Icon name="index" size={short ? 21 : 16} />
        {!short && <><span className={s.says}>{says}</span><Icon name="chevron-down" size={13} /></>}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} placement={placement} label={t(`indexing.add.${where}`)} headed>
        <div className={s.pop}>
          <div className={s.popHead}><span>{t(`indexing.add.${where}`)}</span><AddSwitch where={where} /></div>
          <AddOptions where={where} />
          <MissingModels kinds={missing} onModels={() => { setOpen(false); openOverlay('index', { part: 'models' }); }} />
        </div>
      </Popover>
    </>
  );
}
