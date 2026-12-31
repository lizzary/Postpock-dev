import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useHoursSince } from './hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { Checkbox, Chip, Stepper, Switch } from '../../components/controls.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { AddOptions, AddSwitch, MissingModels, useMissingModels } from './AddOptions.jsx';
import frame from './IndexSheet.module.css';
import s from './AutoPane.module.css';

const setAuto = (auto) => indexActions.updateSettings({ auto });

/** What happens without being asked: indexing posts as they arrive, and the rules for what was left out. */
export function AutoPane({ onModels }) {
  const t = useT();
  const { settings: { auto, remindersOff }, each } = useIndexing();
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
        <h3 className={s.heading}>{t('indexing.auto.rules')}</h3>
        <Switch checked={auto.enabled} label={t('indexing.auto.title')} onChange={(enabled) => setAuto({ enabled })} />
      </div>
      <div className={s.rules} data-off={!auto.enabled} inert={!auto.enabled}>
        <Rule id="count">{each.length > 1 ? <Each of={CountOf} on={auto.rules.count.on} /> : <CountNow {...auto.rules.count} />}</Rule>
        <Rule id="age">{each.length > 1 ? <Each of={AgeOf} on={auto.rules.age.on} /> : <AgeNow {...auto.rules.age} />}</Rule>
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
        <p><Sentence text={t(`indexing.auto.${id}.when`, { n: rule.x })}><Stepper value={rule.x} onChange={(x) => put({ x })} label={name} className={s.x} /></Sentence></p>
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

/** How things stand in every database: the rule is the same, but each of them counts for itself. of: what is said about one */
function Each({ of: Of, on }) {
  const { each } = useIndexing();
  return <ul className={`${s.each} num`}>{each.map((l) => <li key={l.databaseId}><DatabaseTag id={l.databaseId} /><Of {...l} on={on} /></li>)}</ul>;
}
function CountOf({ waiting, schedule, on }) {
  const t = useT();
  const fmt = useFormat();
  const acts = useActs(on);
  const says = (key, n) => <Sentence text={t(`indexing.auto.count.${key}`, { n })}><b>{fmt.number(n)}</b></Sentence>;
  return <><span>{says('now', waiting)}</span>{acts && <span>{t('indexing.auto.next')} · {says('next', schedule.nextCount)}</span>}</>;
}
function AgeOf({ lastIndexedAt, schedule: { timeDueAt }, on }) {
  const t = useT();
  const fmt = useFormat();
  const h = useHoursSince(lastIndexedAt), acts = useActs(on && timeDueAt);
  const says = (key, n) => <Sentence text={t(`indexing.auto.age.${key}`, { n })}><b>{fmt.number(n)}</b></Sentence>;
  return (
    <>
      <span className={s.line}>{t('indexing.auto.age.last')} · {h === Infinity ? t('indexing.never') : h < 1 ? t('indexing.underAnHour') : says('now', Math.floor(h))}</span>
      {acts && <span className={s.line}>{t('indexing.auto.next')} · {says('next', hoursUntil(timeDueAt))}</span>}
    </>
  );
}
/** Does a rule that is on act at all? Not without a model to index posts with. */
const useActs = (on) => !!useIndexing().ready.text && !!on;
/** Whole hours until a moment: the last one counts until it is over. */
const hoursUntil = (at) => Math.max(1, Math.ceil((Date.parse(at) - Date.now()) / 3_600_000));

/** A fact about a rule in words, its number set large. */
function Fact({ name, text, value, note }) {
  return (
    <div className={s.fact}>
      <dt>{name}</dt>
      <dd>{value == null ? text : <Sentence text={text}><b className="kai">{value}</b></Sentence>}</dd>
      {note && <dd className={s.note}>{note}</dd>}
    </div>
  );
}

/** Posts that have to be indexed right now, and at how many the rule acts next. */
function CountNow({ on }) {
  const t = useT();
  const fmt = useFormat();
  const { waiting, schedule: { nextCount: next } } = useIndexing(), acts = useActs(on);
  return (
    <dl className={s.now}>
      <Fact name={t('indexing.auto.now')} text={t('indexing.auto.count.now', { n: waiting })} value={fmt.number(waiting)} />
      {acts && <Fact name={t('indexing.auto.next')} text={t('indexing.auto.count.next', { n: next })} value={fmt.number(next)} />}
    </dl>
  );
}

/** Hours since the last index, and how long until the rule looks whether there is something to do. */
function AgeNow({ on }) {
  const t = useT();
  const fmt = useFormat();
  const { lastIndexedAt, schedule: { timeDueAt } } = useIndexing();
  const h = useHoursSince(lastIndexedAt), acts = useActs(on && timeDueAt), left = hoursUntil(timeDueAt);
  return (
    <dl className={s.now}>
      {h === Infinity ? <Fact name={t('indexing.auto.age.last')} text={t('indexing.never')} />
        : h < 1 ? <Fact name={t('indexing.auto.age.last')} text={t('indexing.underAnHour')} />
          : <Fact name={t('indexing.auto.age.last')} text={t('indexing.auto.age.now', { n: Math.floor(h) })} value={fmt.number(Math.floor(h))} />}
      {acts && <Fact name={t('indexing.auto.next')} text={t('indexing.auto.age.next', { n: left })} value={fmt.number(left)} note={t('indexing.auto.age.note')} />}
    </dl>
  );
}
