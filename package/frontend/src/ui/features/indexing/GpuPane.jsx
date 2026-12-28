import { useState } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, Switch } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { ProgressBar, Spinner, toast } from '../../components/feedback.jsx';
import { GpuArt } from './GpuArt.jsx';
import frame from './IndexSheet.module.css';
import s from './GpuPane.module.css';

/** Where to get what a step is missing. */
const GET = { card: 'https://www.nvidia.com/drivers/', cuda: 'https://developer.nvidia.com/cuda-toolkit-archive', cudnn: 'https://developer.nvidia.com/cudnn-downloads' };
/** "RTX 4070 SUPER": a card's name without its maker, where there is little room. */
export const shortName = (card) => card?.name.replace(/^NVIDIA (GeForce )?/, '') ?? '';

/** Whether this computer has been looked at, or is being looked at now. */
export const wasChecked = (gpu) => gpu.steps.some((x) => x.state !== 'todo' && x.state !== 'waiting');
/** What came of a step, in a word or two. */
export function stepResult(t, fmt, gpu, { id, state, size, installed, version }) {
  if (state === 'checking') return t('indexing.gpu.checking');
  if (id === 'components') return installed ? t(`indexing.gpu.components.${state === 'ok' ? 'found' : 'idle'}`, { size: fmt.bytes(size) }) : '';
  if (state === 'failed') return t(`indexing.gpu.${id}.missing`);
  if (state !== 'ok') return '';
  return id === 'card' ? t('indexing.gpu.card.found', { n: gpu.cards.length }) : version;
}

/**
 * Running the models on an NVIDIA card. A checklist leads there: a card, CUDA and cuDNN (looked for by the backend),
 * then the components PostPock needs (downloaded here). A step that is not met says what to do. Only when all of them
 * are, the card can be switched on. What was downloaded can be downloaded anew, or deleted.
 */
export function GpuPane() {
  const t = useT();
  const fmt = useFormat();
  const { gpu } = useIndexing();
  const { ask, dialog } = useComponentActions();
  const [on, setOn] = useOptimisticToggle(gpu.enabled, (enabled) => indexActions.setGpu({ enabled }));
  const met = Object.fromEntries(gpu.steps.map((x) => [x.id, x.state === 'ok']));
  return (
    <section className={frame.page}>
      <div className={s.band}>
        <div className={s.words}>
          <p>{t('indexing.gpu.desc')}</p>
          {(gpu.ready || gpu.enabled) && !gpu.busy ? (
            <label className={s.power}>
              <Switch checked={on} label={t('indexing.gpu.enable')} onChange={setOn} />
              <span>{t('indexing.gpu.enable')}</span>
            </label>
          ) : (
            <Button variant="primary" tone="art" icon="refresh" loading={gpu.checking} disabled={gpu.busy} onClick={indexActions.checkGpu}>{t(gpu.checking ? 'indexing.gpu.checking' : wasChecked(gpu) ? 'indexing.gpu.checkAgain' : 'indexing.gpu.check')}</Button>
          )}
        </div>
        <GpuArt on={met} busy={gpu.steps.find((x) => x.state === 'checking' || x.state === 'downloading')?.id} running={on} />
      </div>

      <ol className={s.steps}>
        {gpu.steps.map((step, i) => (
          <Step key={step.id} n={i + 1} step={step} result={stepResult(t, fmt, gpu, step)}>
            {step.id === 'components' ? <ComponentsWork step={step} onAsk={ask} /> : step.state === 'failed' ? <Guide step={step} /> : step.id === 'card' && step.state === 'ok' && <Cards gpu={gpu} />}
          </Step>
        ))}
      </ol>
      {(gpu.ready || gpu.enabled) && !gpu.busy && <Button variant="quiet" size="sm" icon="refresh" className={s.recheck} onClick={indexActions.checkGpu}>{t('indexing.gpu.checkAgain')}</Button>}
      {dialog}
    </section>
  );
}

const MARK = { ok: 'check', failed: 'close' };
export function StepMark({ n, state }) {
  return <span className={s.mark} data-state={state}>{state === 'checking' || state === 'downloading' ? <Spinner size={16} /> : MARK[state] ? <Icon name={MARK[state]} size={14} stroke={2.4} /> : n}</span>;
}

/** One line of the checklist: what is needed and what for, what came of it, and what there is to do about it. */
function Step({ n, step: { id, state }, result, children }) {
  const t = useT();
  return (
    <li className={s.step} data-state={state}>
      <StepMark n={n} state={state} />
      <div className={s.body}>
        <div className={s.stepHead}>
          <h4>{t(`indexing.gpu.${id}.title`)}</h4>
          <span className={`${s.result} num`} role="status">{result}</span>
        </div>
        <p className={s.desc}>{t(`indexing.gpu.${id}.desc`)}</p>
        {children}
      </div>
    </li>
  );
}

/** How to get what a step did not find. */
export function Guide({ step: { id, need } }) {
  const t = useT();
  return (
    <div className={s.guide}>
      <ol>{[1, 2, 3].map((k) => <li key={k}>{t(`indexing.gpu.${id}.how${k}`, { v: need })}</li>)}</ol>
      <div className={s.guideActions}>
        <a className={s.get} href={GET[id]} target="_blank" rel="noreferrer">{t(`indexing.gpu.${id}.get`)}<Icon name="arrow-up-right" size={14} /></a>
        <Button size="sm" icon="refresh" onClick={indexActions.checkGpu}>{t('indexing.gpu.checkAgain')}</Button>
      </div>
    </div>
  );
}

/** The cards that were found. Once everything is ready, this is also where to choose the ones to use. */
export function Cards({ gpu }) {
  const t = useT();
  const fmt = useFormat();
  const choosing = gpu.ready && !gpu.checking;
  const [devices, setDevices] = useOptimisticToggle(gpu.devices, (next) => indexActions.setGpu({ devices: next }));
  const toggle = (id, on) => {
    const next = on ? [...devices, id] : devices.filter((x) => x !== id);
    if (next.length) setDevices(next); else toast(t('indexing.gpu.oneNeeded'), { icon: 'gpu' });
  };
  return (
    <>
      {choosing && <p className={s.choose}>{t('indexing.gpu.use')}</p>}
      <ul className={s.cards} aria-label={t(choosing ? 'indexing.gpu.use' : 'indexing.gpu.card.title')}>
        {gpu.cards.map((c) => {
          const used = choosing && devices.includes(c.id);
          const about = <span className={s.cardText}><b>{c.name}</b><span className="num">{choosing && !c.usable ? t('indexing.gpu.unusable') : t('indexing.gpu.memory', { size: fmt.bytes(c.memory), driver: c.driver })}</span></span>;
          return (
            <li key={c.id} className={s.card} data-on={used}>
              {choosing
                ? <Checkbox checked={used} disabled={!c.usable} onChange={(on) => toggle(c.id, on)} label={about} className={s.pick} />
                : <><Icon name="gpu" size={19} />{about}</>}
            </li>
          );
        })}
      </ul>
    </>
  );
}

/**
 * Downloading everything for the graphics card anew, or deleting it. Both are asked about first. → { ask('again' | 'delete'), dialog }
 * The dialog belongs where it stays: what it was asked from may be gone by the time it is answered.
 */
export function useComponentActions() {
  const t = useT();
  const fmt = useFormat();
  const { size } = useIndexing().gpu.steps.find((x) => x.id === 'components');
  const [asked, setAsked] = useState({ open: false, what: 'again' }), again = asked.what === 'again';
  const close = () => setAsked((a) => ({ ...a, open: false }));
  const run = async () => {
    close();
    if (again) indexActions.reinstallGpuComponents();
    else if ((await indexActions.deleteGpuComponents()).ok) toast(t('indexing.gpu.components.deleted'), { icon: 'trash' });
  };
  const dialog = (
    <Dialog open={asked.open} onClose={close} size="sm" title={t(`indexing.gpu.components.${asked.what}Title`)}
      footer={<>
        <Button variant="ghost" onClick={close}>{t('common.cancel')}</Button>
        <Button variant={again ? 'primary' : 'danger'} icon={again ? 'refresh' : 'trash'} data-autofocus onClick={run}>{t(again ? 'indexing.gpu.components.againConfirm' : 'common.delete')}</Button>
      </>}>
      <div className={s.ask}>
        <p>{t(`indexing.gpu.components.${asked.what}Body`, { size: fmt.bytes(size) })}</p>
        <p>{t('indexing.gpu.components.stays')}</p>
      </div>
    </Dialog>
  );
  return { ask: (what) => setAsked({ open: true, what }), dialog };
}

/** The components: the button to get them, how far that is, trying again, and once they are here starting over or deleting them. onAsk: see useComponentActions */
export function ComponentsWork({ step, onAsk }) {
  const t = useT();
  const fmt = useFormat();
  const p = step.progress;
  if (p) return (
    <div className={s.loading}>
      <ProgressBar value={p.done} max={p.total} indeterminate={p.stage !== 'downloading'} />
      <span className="num">{p.stage === 'downloading' ? t('indexing.models.progress', { done: fmt.bytes(p.done), total: fmt.bytes(p.total) }) : t(`tasks.stages.${p.stage}`)}</span>
      <Button variant="ghost" size="sm" disabled={!p.cancelable} onClick={indexActions.cancelGpuComponents}>{t('common.cancel')}</Button>
    </div>
  );
  if (step.busy) return null;
  if (step.state === 'available') return <Button size="sm" icon="download" className={s.get2} onClick={indexActions.installGpuComponents}>{t('indexing.gpu.components.get', { size: fmt.bytes(step.size) })}</Button>;
  // they can be here and of no use, when the card or what it needs has gone: then all there is to do is to clear them away
  if (step.installed) return (
    <div className={s.here}>
      {step.canInstall && <Button size="sm" icon="refresh" onClick={() => onAsk('again')}>{t('indexing.gpu.components.again')}</Button>}
      <Button variant="ghost" size="sm" icon="trash" className={s.remove} onClick={() => onAsk('delete')}>{t('indexing.gpu.components.delete')}</Button>
    </div>
  );
  return step.state === 'failed' && (
    <div className={s.retry}><span><Icon name="alert" size={14} />{errorText(t, { code: step.error })}</span><Button size="sm" icon="refresh" onClick={indexActions.installGpuComponents}>{t('common.retry')}</Button></div>
  );
}
