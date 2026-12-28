import { useRef } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { ProgressBar } from '../../components/feedback.jsx';
import { KINDS, Model, aboutModel, useModelActions } from './ModelLists.jsx';
import s from './ModelPicker.module.css';

/**
 * The index models where there is little room: a field per kind with the model in use, which opens the list to choose
 * from. However many models there are, it stays two lines. Downloads go on below the field when the list is closed.
 * open: the kind whose list is open, or null
 */
export function ModelPicker({ open, onOpen }) {
  const { models } = useIndexing();
  const { use, ask, dialog } = useModelActions();
  return (
    <div className={s.form}>
      {KINDS.map(([kind, icon]) => (
        <Field key={kind} kind={kind} icon={icon} models={models.filter((m) => m.kind === kind)} open={open === kind} onOpen={(on) => onOpen(on ? kind : null)}
          onUse={(m) => { onOpen(null); use(m); }} onAsk={(what, m) => { onOpen(null); ask(what, m); }} />
      ))}
      {dialog}
    </div>
  );
}

function Field({ kind, icon, models, open, onOpen, onUse, onAsk }) {
  const t = useT();
  const fmt = useFormat();
  const field = useRef(null);
  const used = models.find((m) => m.inUse);
  const label = t(`indexing.settings.${kind}Model`);
  return (
    <div className={s.row}>
      <div className={s.label}><Icon name={icon} size={18} /><span>{label}<small>{t(`indexing.reach.${kind}`)}</small></span></div>
      <div className={s.side}>
        <button ref={field} type="button" className={s.field} data-empty={!used} aria-haspopup="dialog" aria-expanded={open} aria-label={`${label}: ${used?.name ?? t('indexing.noModel')}`} onClick={() => onOpen(!open)}>
          <span className={s.value}>
            <b>{used?.name ?? t('indexing.chooseModel')}</b>
            <small className="num">{used ? aboutModel(fmt, used) : t('indexing.noModel')}</small>
          </span>
          <Icon name="chevron-down" size={15} />
        </button>
        {models.filter((m) => m.progress || m.state === 'failed').map((m) => <Arriving key={m.id} m={m} />)}
        <Popover open={open} onClose={() => onOpen(false)} anchor={field} placement="bottom-end" offset={6} label={label}>
          <ul className={s.list} tabIndex={-1} data-autofocus>{models.map((m) => <Model key={m.id} m={m} pick onUse={() => onUse(m)} onAsk={(what) => onAsk(what, m)} />)}</ul>
        </Popover>
      </div>
    </div>
  );
}

/** A model on its way, or one that did not make it. */
function Arriving({ m }) {
  const t = useT();
  const fmt = useFormat();
  const p = m.progress;
  return (
    <div className={s.arriving} data-failed={!p}>
      <span className={s.arrivingName}>{m.name}</span>
      <span className={`${s.arrivingState} num`} role="status">{!p ? errorText(t, { code: m.error }) : p.stage === 'downloading' ? t('indexing.models.progress', { done: fmt.bytes(p.done), total: fmt.bytes(p.total) }) : t(`tasks.stages.${p.stage}`)}</span>
      {p ? <Button variant="ghost" size="sm" disabled={!p.cancelable} onClick={() => indexActions.cancelDownload(m.id)}>{t('common.cancel')}</Button>
        : <Button variant="ghost" size="sm" icon="refresh" onClick={() => indexActions.downloadModel(m.id)}>{t('common.retry')}</Button>}
      {p && <ProgressBar value={p.done} max={p.total} indeterminate={p.stage !== 'downloading'} className={s.bar} />}
    </div>
  );
}
