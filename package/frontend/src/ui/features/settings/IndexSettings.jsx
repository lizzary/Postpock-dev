import { useState } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import { useHoursAgo } from '../indexing/hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, Switch } from '../../components/controls.jsx';
import { ProgressRing } from '../../components/feedback.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import { AddSwitch, MissingModels, WHAT, useMissingModels } from '../indexing/AddOptions.jsx';
import { ModelPicker } from '../indexing/ModelPicker.jsx';
import { Cards, ComponentsWork, Guide, StepMark, stepResult, useComponentActions, wasChecked } from '../indexing/GpuPane.jsx';
import frame from './SettingsDialog.module.css';
import s from './IndexSettings.module.css';

/** Indexing in the settings: the way to its page, and the same models, choices and graphics card as there, in little room. */
export function IndexSetting({ onOpen }) {
  const t = useT();
  const fmt = useFormat();
  const { coverage: { posts }, lastIndexedAt } = useIndexing();
  const ago = useHoursAgo(lastIndexedAt);
  const [picking, setPicking] = useState(null);           // the kind of model being chosen
  return (
    <>
      <button type="button" className={frame.keysCard} onClick={onOpen}>
        <ProgressRing value={posts.total ? posts.indexed / posts.total : 0} size={44} stroke={2.4} className={frame.indexRing}><Icon name="index" size={19} /></ProgressRing>
        <span className={frame.backupText}>
          <span className={frame.backupTitle}>{t('indexing.settings.card')}</span>
          <span className={`${frame.backupMeta} num`}>{t('indexing.settings.meta', { n: fmt.number(posts.indexed), total: fmt.number(posts.total) })}</span>
          <span className={`${frame.backupMeta} num`}>{lastIndexedAt ? t('indexing.lastIndexed', { time: ago }) : t('indexing.never')}</span>
        </span>
        <span className={frame.backupGo}>{t('settings.open')}<Icon name="arrow-right" size={15} /></span>
      </button>
      <section className={frame.block}><ModelPicker open={picking} onOpen={setPicking} /></section>
      <OnArrival onModels={setPicking} />
      <GpuSetting />
    </>
  );
}

/** What to index when posts are added: a small table, one line for each way they arrive. */
function OnArrival({ onModels }) {
  const t = useT();
  const { settings } = useIndexing();
  const missing = useMissingModels('onSync', 'onCreate');
  return (
    <section className={frame.block}>
      <div className={s.line} data-head="true">
        <h4 className={s.title}>{t('indexing.add.title')}</h4>
        {WHAT.map(([k]) => <Tooltip key={k} label={t(`indexing.add.tips.${k}`)}><span className={s.column}>{t(`indexing.add.${k}`)}</span></Tooltip>)}
      </div>
      {[['onSync', 'sync'], ['onCreate', 'edit']].map(([where, icon]) => {
        const want = settings[where], name = t(`indexing.add.${where}`);
        return (
          <div key={where} className={s.line} role="group" aria-label={name}>
            <span className={s.name}><Icon name={icon} size={17} />{name}</span>
            {WHAT.map(([k]) => (
              <Checkbox key={k} className={s.cell} checked={want[k]} disabled={!want.enabled} aria-label={t(`indexing.add.${k}`)}
                onChange={(on) => indexActions.updateSettings({ [where]: { [k]: on } })} />
            ))}
            <AddSwitch where={where} />
          </div>
        );
      })}
      {missing.length > 0 && <div className={s.missing}><MissingModels kinds={missing} onModels={onModels} /></div>}
    </section>
  );
}

/** The graphics card: the checks in one row, and below them only what the first unmet one asks for. */
function GpuSetting() {
  const t = useT();
  const fmt = useFormat();
  const { gpu } = useIndexing();
  const { ask, dialog } = useComponentActions();
  const [on, setOn] = useOptimisticToggle(gpu.enabled, (enabled) => indexActions.setGpu({ enabled }));
  const usable = gpu.ready && !gpu.checking, checked = wasChecked(gpu);
  const next = gpu.steps.find((x) => x.state !== 'ok'), components = gpu.steps.at(-1);
  const work = <ComponentsWork step={components} onAsk={ask} />;
  return (
    <section className={frame.block}>
      <div className={`${frame.blockHead} ${s.gpuHead}`}>
        <span className={frame.blockIcon}><Icon name="gpu" size={18} /></span>
        <div className={frame.blockText}>
          <h4 className={frame.blockTitle}>{t('indexing.parts.gpu')}</h4>
          <p className={frame.blockDesc}>{t('indexing.gpu.desc')}</p>
        </div>
        {usable || (gpu.enabled && !gpu.busy) ? <Switch checked={on} label={t('indexing.gpu.enable')} onChange={setOn} />
          : next?.state !== 'failed' && <Button size="sm" icon="refresh" className={s.check} disabled={gpu.busy} loading={gpu.checking} onClick={indexActions.checkGpu}>{t(gpu.checking ? 'indexing.gpu.checking' : checked ? 'indexing.gpu.checkAgain' : 'indexing.gpu.check')}</Button>}
      </div>
      {usable ? (
        <div className={s.gpuBody}>
          <Cards gpu={gpu} />
          <Button variant="quiet" size="sm" icon="refresh" className={s.again} onClick={indexActions.checkGpu}>{t('indexing.gpu.checkAgain')}</Button>
          <div className={s.components}>
            <p><b>{t('indexing.gpu.components.title')}</b><span className="num">{stepResult(t, fmt, gpu, components)}</span></p>
            {work}
          </div>
        </div>
      ) : checked && (
        <div className={s.gpuBody}>
          <ol className={s.steps}>
            {gpu.steps.map((x, i) => (
              <li key={x.id} className={s.step} data-state={x.state}>
                <StepMark n={i + 1} state={x.state} />
                <span className={s.stepName}>{t(`indexing.gpu.${x.id}.title`)}</span>
                <span className={`${s.stepResult} num`} role="status">{stepResult(t, fmt, gpu, x)}</span>
              </li>
            ))}
          </ol>
          {next.id !== 'components' && next.state === 'failed' && <Guide step={next} />}
          {(next.id === 'components' || components.installed) && work}
        </div>
      )}
      {dialog}
    </section>
  );
}
