import { indexActions, reminderStep, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useHoursSince } from './hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { Checkbox, Chip, Stepper, Switch } from '../../components/controls.jsx';
import { AddOptions, AddSwitch, MissingModels, useMissingModels } from './AddOptions.jsx';
import frame from './IndexSheet.module.css';
import s from './AutoPane.module.css';

const setAuto = (auto) => indexActions.updateSettings({ auto });

/** What happens without being asked: indexing posts as they arrive, and the rules for what was left out. */
export function AutoPane({ onModels }) {
  const t = useT();
  const { settings: { auto, remindersOff } } = useIndexing();
  const missing = useMissingModels('onSync', 'onCreate');
  return (
    <section className={frame.page}>
      <h3 className={s.heading}>{t('indexing.add.title')}</h3>
      <div className={s.card}>
        {[['onSync', 'sync'], ['onCreate', 'edit']].map(([where, icon]) => (
          <div key={where} className={s.arrive}>
            <span className={s.arriveName}><Icon name={icon} size={17} />{t(`indexing.add.${where}`)}</span>
            <AddOptions where={where} />
            <AddSwitch where={where} />
          </div>
        ))}
      </div>
      <div className={s.missing}><MissingModels kinds={missing} onModels={onModels} /></div>

      <div className={s.autoHead}>
        <h3 className={s.heading}>{t('indexing.auto.title')}</h3>
        <Switch checked={auto.enabled} label={t('indexing.auto.title')} onChange={(enabled) => setAuto({ enabled })} />
      </div>
      <div className={s.rules} data-off={!auto.enabled} inert={!auto.enabled}>
        <Rule id="count"><CountNow x={auto.rules.count.x} /></Rule>
        <Rule id="age"><AgeNow x={auto.rules.age.x} /></Rule>
      </div>
      {auto.enabled && remindersOff && (
        <p className={s.muted}><Icon name="bell-off" size={16} /><span>{t('indexing.auto.muted')}</span><button type="button" onClick={() => indexActions.updateSettings({ remindersOff: false })}>{t('indexing.auto.unmute')}</button></p>
      )}
    </section>
  );
}

/** A sentence with something other than words at its {x}. */
function Sentence({ text, children }) {
  const [before, after] = text.split('{x}');
  return <>{before}{children}{after}</>;
}

/** One rule: when it applies, how things stand right now, and what it does then. Any number of them can be on. */
function Rule({ id, children }) {
  const t = useT();
  const { settings: { auto, remindersOff } } = useIndexing();
  const rule = auto.rules[id];
  const put = (part) => setAuto({ rules: { [id]: part } });
  const name = t(`indexing.auto.${id}.name`);
  return (
    <article className={s.rule} data-on={rule.on}>
      <div className={s.when}>
        <Checkbox checked={rule.on} onChange={(on) => put({ on })} aria-label={name} />
        <p><Sentence text={t(`indexing.auto.${id}.when`)}><Stepper value={rule.x} onChange={(x) => put({ x })} label={name} className={s.x} /></Sentence></p>
      </div>
      {children}
      <div className={s.then}>
        <span className={s.thenLabel}>{t('indexing.auto.then')}</span>
        <Chip icon={remindersOff ? 'bell-off' : 'bell'} selected={rule.remind} disabled={!rule.on} onClick={() => put({ remind: !rule.remind })}>{t('indexing.auto.remind')}</Chip>
        <Chip icon="bolt" selected={rule.background} disabled={!rule.on} onClick={() => put({ background: !rule.background })}>{t('indexing.auto.background')}</Chip>
      </div>
      {rule.on && !rule.remind && !rule.background && <p className={s.hint}><Icon name="alert" size={14} />{t('indexing.auto.nothing')}</p>}
    </article>
  );
}

/** Posts without an index right now, on a ruler whose marks are where the rule speaks up. */
function CountNow({ x }) {
  const t = useT();
  const fmt = useFormat();
  const { unindexed } = useIndexing();
  const step = reminderStep(x), next = (Math.floor(unindexed / step) + 1) * step, first = Math.max(0, next - 4 * step);
  return (
    <div className={s.now}>
      <p className={s.live}><Sentence text={t('indexing.auto.count.now', { n: unindexed })}><b>{fmt.number(unindexed)}</b></Sentence></p>
      <Ruler from={first} to={next} at={unindexed} marks={Array.from({ length: (next - first) / step + 1 }, (_, i) => first + i * step).map((v) => ({ at: v, label: fmt.number(v), next: v === next }))} />
      <p className={`${s.note} num`}>{x < step ? t('indexing.auto.count.least', { n: step }) : t('indexing.auto.count.next', { n: fmt.number(next) })}</p>
    </div>
  );
}

/** Hours since the last index, on the way to the rule's x. */
function AgeNow({ x }) {
  const t = useT();
  const fmt = useFormat();
  const { lastIndexedAt } = useIndexing();
  const h = useHoursSince(lastIndexedAt), over = h > x, to = over && h < Infinity ? h * 1.12 : x;
  const text = !lastIndexedAt ? t('indexing.never') : h < 1 ? t('indexing.lastIndexed', { time: t('indexing.underAnHour') }) : t('indexing.auto.age.now', { n: Math.floor(h) });
  return (
    <div className={s.now}>
      <p className={s.live}><Sentence text={text}><b>{fmt.number(Math.floor(h))}</b></Sentence></p>
      <Ruler from={0} to={to} at={h} marks={[{ at: 0, label: '0' }, { at: x, label: t('indexing.auto.age.hours', { n: fmt.number(x) }), next: true }]} over={over} />
      <p className={s.note}>{t('indexing.auto.age.note')}</p>
    </div>
  );
}

/** A line with marks on it, lit up to where things stand. marks: [{ at, label, next }] */
function Ruler({ from, to, at, marks, over }) {
  const x = (v) => `${((Math.min(to, Math.max(from, v)) - from) / (to - from)) * 100}%`;
  return (
    <div className={s.ruler} data-over={!!over} aria-hidden="true">
      <span className={s.lit} style={{ width: x(at) }} />
      {marks.map((m) => <span key={m.at} className={`${s.mark} num`} data-passed={m.at <= at} data-next={!!m.next} style={{ left: x(m.at) }}>{m.label}</span>)}
      <span className={s.here} style={{ left: x(at) }} />
    </div>
  );
}
