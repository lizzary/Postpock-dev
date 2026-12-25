import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, Switch } from '../../components/controls.jsx';
import { ProgressBar, Spinner, toast } from '../../components/feedback.jsx';
import { GpuArt } from './GpuArt.jsx';
import frame from './IndexSheet.module.css';
import s from './GpuPane.module.css';

/** Where to get what a step is missing. */
const GET = { card: 'https://www.nvidia.com/drivers/', cuda: 'https://developer.nvidia.com/cuda-toolkit-archive', cudnn: 'https://developer.nvidia.com/cudnn-downloads' };
/** "RTX 4070 SUPER": a card's name without its maker, where there is little room. */
export const shortName = (card) => card?.name.replace(/^NVIDIA (GeForce )?/, '') ?? '';

/**
 * Running the models on an NVIDIA card. A checklist leads there: a card, CUDA and cuDNN (looked for by the backend),
 * then the components PostPock needs (downloaded here). A step that is not met says what to do. Only when all of them
 * are, the card can be switched on.
 */
export function GpuPane() {
  const t = useT();
  const { gpu } = useIndexing();
  const [on, setOn] = useOptimisticToggle(gpu.enabled, (enabled) => indexActions.setGpu({ enabled }));
  const step = Object.fromEntries(gpu.steps.map((x) => [x.id, x]));
  const met = Object.fromEntries(gpu.steps.map((x) => [x.id, x.state === 'ok']));
  const checked = gpu.steps.some((x) => x.state !== 'todo' && x.state !== 'waiting');
  return (
    <section className={frame.page}>
      <div className={s.band}>
        <div className={s.words}>
          <h3>{t('indexing.parts.gpu')}</h3>
          <p>{t('indexing.gpu.desc')}</p>
          {gpu.ready && !gpu.checking ? (
            <label className={s.power}>
              <Switch checked={on} label={t('indexing.gpu.enable')} onChange={setOn} />
              <span>{t('indexing.gpu.enable')}</span>
            </label>
          ) : (
            <Button variant="primary" tone="art" icon="refresh" loading={gpu.checking} onClick={indexActions.checkGpu}>{t(gpu.checking ? 'indexing.gpu.checking' : checked ? 'indexing.gpu.checkAgain' : 'indexing.gpu.check')}</Button>
          )}
        </div>
        <GpuArt on={met} busy={gpu.steps.find((x) => x.state === 'checking' || x.state === 'downloading')?.id} running={on} />
      </div>

      <ol className={s.steps}>
        <Step n={1} step={step.card} found={gpu.cards.length > 0 && step.card.state !== 'checking' && t('indexing.gpu.card.found', { n: gpu.cards.length })}>
          {step.card.state === 'ok' && <Cards gpu={gpu} />}
        </Step>
        <Step n={2} step={step.cuda} found={gpu.cards.find((c) => c.cuda)?.cuda} />
        <Step n={3} step={step.cudnn} found={gpu.cards.find((c) => c.cudnn)?.cudnn} />
        <Components n={4} step={step.components} />
      </ol>
      {gpu.ready && !gpu.checking && <Button variant="quiet" size="sm" icon="refresh" className={s.recheck} onClick={indexActions.checkGpu}>{t('indexing.gpu.checkAgain')}</Button>}
    </section>
  );
}

const MARK = { ok: 'check', failed: 'close' };
/** One line of the checklist: what is needed and what for, what was found, and how to get it when it was not. */
function Step({ n, step, found, children }) {
  const t = useT();
  const { id, state } = step;
  return (
    <li className={s.step} data-state={state}>
      <span className={s.mark}>{state === 'checking' || state === 'downloading' ? <Spinner size={16} /> : MARK[state] ? <Icon name={MARK[state]} size={14} stroke={2.4} /> : n}</span>
      <div className={s.body}>
        <div className={s.stepHead}>
          <h4>{t(`indexing.gpu.${id}.title`)}</h4>
          <span className={`${s.result} num`} role="status">{state === 'ok' ? found : state === 'failed' ? t(`indexing.gpu.${id}.missing`) : state === 'checking' ? t('indexing.gpu.checking') : ''}</span>
        </div>
        <p className={s.desc}>{t(`indexing.gpu.${id}.desc`)}</p>
        {state === 'failed' && (
          <div className={s.guide}>
            <ol>{[1, 2, 3].map((k) => <li key={k}>{t(`indexing.gpu.${id}.how${k}`, { v: step.need })}</li>)}</ol>
            <div className={s.guideActions}>
              <a className={s.get} href={GET[id]} target="_blank" rel="noreferrer">{t(`indexing.gpu.${id}.get`)}<Icon name="arrow-up-right" size={14} /></a>
              <Button size="sm" icon="refresh" onClick={indexActions.checkGpu}>{t('indexing.gpu.checkAgain')}</Button>
            </div>
          </div>
        )}
        {children}
      </div>
    </li>
  );
}

/** The cards that were found. Once everything is ready, this is also where to choose the ones to use. */
function Cards({ gpu }) {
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

function Components({ n, step }) {
  const t = useT();
  const fmt = useFormat();
  const p = step.progress;
  return (
    <Step n={n} step={step.state === 'failed' ? { ...step, state: 'available' } : step} found={t('indexing.gpu.components.found')}>
      {step.state === 'available' && <Button size="sm" icon="download" className={s.get2} onClick={indexActions.installGpuComponents}>{t('indexing.gpu.components.get', { size: fmt.bytes(step.size) })}</Button>}
      {step.state === 'failed' && (
        <div className={s.retry}><span><Icon name="alert" size={14} />{t(`tasks.errors.${step.error}`)}</span><Button size="sm" icon="refresh" onClick={indexActions.installGpuComponents}>{t('common.retry')}</Button></div>
      )}
      {p && (
        <div className={s.loading}>
          <ProgressBar value={p.done} max={p.total} indeterminate={p.stage !== 'downloading'} />
          <span className="num">{p.stage === 'downloading' ? t('indexing.models.progress', { done: fmt.bytes(p.done), total: fmt.bytes(p.total) }) : t(`tasks.stages.${p.stage}`)}</span>
          <Button variant="ghost" size="sm" onClick={indexActions.cancelGpuComponents}>{t('common.cancel')}</Button>
        </div>
      )}
    </Step>
  );
}
