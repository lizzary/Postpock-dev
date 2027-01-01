import { useEffect, useMemo, useRef, useState } from 'react';
import { taskActions, useUpdates } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { habit } from '../../lib/habit.js';
import { fadeAway } from '../../lib/motion.js';
import { useGlide } from '../../lib/useGlide.js';
import { useKept } from '../../lib/useKept.js';
import { useSlim, useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Moon } from '../../icons/Moon.jsx';
import { Button, IconButton, Tick } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Empty, ProgressBar, Spinner, useToastsAbove } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import { Sheet, useEscape } from '../../components/overlay.jsx';
import { useTaskText } from '../tasks/TasksPanel.jsx';
import { Comparison } from './Comparison.jsx';
import { useDeciding, useFacts, useLooking, useRounds, useUpdating } from './updateHooks.js';
import s from './UpdatesSheet.module.css';

const NONE = [];
const splitHabit = habit('updatesSplit', false);
const keyOf = (u) => u.authorId + ':' + u.remoteId;
/** Nothing is lost with it, neither of the post nor of what somebody has changed in it. */
const isSafe = (u) => !u.difference.less && !u.modified;

/**
 * New versions of posts beside what is in the database: what has been fetched is looked at here, and nothing changes before
 * it is confirmed. Posts that were asked for just now come first and appear as they arrive; those that still wait from
 * earlier are below them. One that would lose something has to be picked by hand.
 * first: the post to begin with
 */
export default function UpdatesSheet({ open, onClose, first, nonce }) {
  const t = useT();
  const query = useUpdates(open);
  const list = useKept(query.data, !open), rounds = useKept(useRounds(), !open);
  const { posts, running, ended, problems } = rounds;
  useLooking(open, running.length > 0);
  // What has come of a round is known once the list was read again after it, and not when its last task ends.
  const over = !running.length && ended.length > 0;
  const [known, setKnown] = useState(false), before = useRef(null);
  useEffect(() => {
    if (!over || !open) { setKnown(false); return; }
    before.current = query.data;
    query.refetch();
  }, [over, open]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (over && open && query.data !== before.current) setKnown(true); }, [over, open, query.data]);
  const { fetch } = useUpdating();
  const { apply, keep } = useDeciding();
  const { close } = useOverlays();
  const small = useSmall(), slim = useSlim();
  const side = useRef(null);

  const order = useMemo(() => new Map(posts.map((p, i) => [p.key, i])), [posts]);
  const now = (list ?? NONE).filter((u) => order.has(keyOf(u))).sort((a, b) => order.get(keyOf(a)) - order.get(keyOf(b)));
  const earlier = (list ?? NONE).filter((u) => !order.has(keyOf(u)));
  const all = [...now, ...earlier];

  // ---------------------------------------------------------------- which one is looked at, and which are picked
  const [at, setAt] = useState(null), place = useRef(0);
  const [step, setStep] = useState('list');               // on a phone the list and the comparison follow each other
  const [marks, setMarks] = useState(() => new Map());    // what was picked or left out by hand, by update
  useEffect(() => { if (open) { setAt(first?.postId ?? null); setStep(first ? 'comparison' : 'list'); setMarks(new Map()); } }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps
  // the one that is decided on gives way to the next, which takes its place
  const shown = all.find((u) => u.postId === at) ?? all[Math.min(place.current, all.length - 1)];
  useEffect(() => { if (shown) place.current = all.indexOf(shown); });
  const isOn = (u) => marks.get(u.id) ?? (isSafe(u) && (!order.size || order.has(keyOf(u))));
  const mark = (some, on) => setMarks((cur) => new Map([...cur, ...some.map((u) => [u.id, on])]));
  const picked = all.filter(isOn), risky = picked.filter((u) => u.difference.less).length;
  const several = all.length > 1 || (all.length > 0 && posts.length > 1);
  const comparing = !small || !several || step === 'comparison';
  useEscape(open && small && several && step === 'comparison', () => setStep('list'));

  // ---------------------------------------------------------------- what can be done with them
  const [busy, setBusy] = useState(false);
  const holdPlaces = useGlide(side, '[data-update]', all.map((u) => u.id).join());
  const leave = (some) => {
    for (const u of some) { const row = side.current?.querySelector(`[data-update="${CSS.escape(u.id)}"]`); if (row) fadeAway(row, row.closest('[role="dialog"]')); }
    holdPlaces();
    setStep('list');
    if (some.length === all.length && !running.length && !problems.size) onClose();
  };
  const put = async (some) => {
    if (busy || !some.length) return;
    setBusy(true);
    try {
      const done = await apply(some);
      if (done?.length) leave(some.filter((u) => done.includes(u.postId)));
    } finally { setBusy(false); }
  };
  const leaveAsIs = (some) => { leave(some); keep(some); };
  // the original of a post that was only changed here is no news, so it has to be asked for as such
  const again = (u) => fetch([u], { more: true, restore: !u.changed });
  const menu = (u) => ({
    type: 'post', post: { id: u.postId, title: u.title }, leave: () => { close('updates'); close('sync'); },
    also: [[{ icon: 'changes', label: t('updates.applyThis'), onClick: () => put([u]) }, { icon: 'shield', label: t('updates.keep'), onClick: () => leaveAsIs([u]) }], [{ icon: 'refresh', label: t('updates.again'), onClick: () => again(u) }]],
  });

  const [split, setSplit] = useState(splitHabit.get);
  const deciding = shown && <Deciding update={shown} busy={busy} onApply={() => put([shown])} onKeep={() => leaveAsIs([shown])} compact={several && !small} />;
  return (
    <Sheet open={open} onClose={onClose} label={t('updates.title')}>
      <div className={s.sheet}>
        <header className={s.head}>
          {small && several && comparing
            ? <IconButton icon="arrow-left" label={t('common.back')} tip={false} className={s.back} onClick={() => setStep('list')} />
            : <span className={s.mark}><Icon name="changes" size={20} /></span>}
          <h2 className={s.title}>{t('updates.title')}</h2>
          <IconButton icon="close" label={t('common.close')} onClick={onClose} />
        </header>
        {!all.length ? <Outcome query={query} rounds={rounds} known={known} onAgain={(some) => fetch(some)} onClose={onClose} /> : (
          <>
            <div className={s.main} data-several={several} data-step={comparing ? 'comparison' : 'list'}>
              {several && (
                <aside ref={side} className={s.side}>
                  <Progress tasks={running} />
                  <ul className={s.list}>
                    {now.length > 0 && earlier.length > 0 && <li className={s.group}>{t('updates.now')}</li>}
                    {now.map((u) => <Row key={u.id} update={u} on={isOn(u)} shown={u === shown && !small} onMark={(on) => mark([u], on)} onShow={() => { setAt(u.postId); setStep('comparison'); }} menu={() => menu(u)} />)}
                    {now.length > 0 && earlier.length > 0 && <li className={s.group}>{t('updates.earlier')}</li>}
                    {earlier.map((u) => <Row key={u.id} update={u} on={isOn(u)} shown={u === shown && !small} onMark={(on) => mark([u], on)} onShow={() => { setAt(u.postId); setStep('comparison'); }} menu={() => menu(u)} />)}
                  </ul>
                  <Others rounds={rounds} known={known} ready={now} onAgain={(some) => fetch(some, { more: true })} />
                </aside>
              )}
              {comparing && shown && (
                <Comparison key={shown.postId} update={shown} split={split && !slim} onSplit={slim ? null : (on) => { splitHabit.set(on); setSplit(on); }}
                  fetching={rounds.fetching.has(keyOf(shown))} onAgain={() => again(shown)} deciding={several && !small ? deciding : null} />
              )}
            </div>
            <Foot>
              {several && !(small && comparing) ? (
                <>
                  <button type="button" role="checkbox" aria-checked={picked.length === all.length ? true : picked.length ? 'mixed' : false} className={s.all} onClick={() => mark(all, picked.length !== all.length)}>
                    <Tick state={!picked.length ? 'off' : picked.length === all.length ? 'on' : 'mixed'} size={17} /><span className="num">{t('sync.selected', { n: picked.length })}</span>
                  </button>
                  {risky > 0 && <span className={s.risky}><Icon name="alert" size={15} />{t('updates.someLess', { n: risky })}</span>}
                  <div className={s.go}>
                    <Button variant="ghost" disabled={busy || !picked.length} onClick={() => leaveAsIs(picked)}>{t('updates.keepN', { n: picked.length })}</Button>
                    <Button variant={picked.every(isSafe) ? 'primary' : 'danger'} icon="changes" loading={busy} disabled={busy || !picked.length} onClick={() => put(picked)}>{t('updates.applyN', { n: picked.length })}</Button>
                  </div>
                </>
              ) : <div className={s.go}>{deciding}</div>}
            </Foot>
          </>
        )}
      </div>
    </Sheet>
  );
}

/** The bar at the lower edge. It comes and goes with what there is to decide, and messages stand over it meanwhile. */
function Foot({ children }) {
  const bar = useRef(null);
  useToastsAbove(bar);
  return <footer ref={bar} className={s.foot}>{children}</footer>;
}

/** What is done with the one that is looked at. compact: beside its title, rather than in the bar at the lower edge */
function Deciding({ update, busy, onApply, onKeep, compact }) {
  const t = useT();
  const size = compact ? 'sm' : 'md', safe = isSafe(update);
  return (
    <>
      <Button variant={compact ? 'ghost' : 'secondary'} size={size} disabled={busy} onClick={onKeep}>{t('updates.keep')}</Button>
      <Button variant={!safe ? 'danger' : compact ? 'secondary' : 'primary'} size={size} icon={compact ? undefined : 'changes'} loading={busy && !compact} disabled={busy} onClick={onApply}>{t(safe ? 'updates.applyThis' : 'updates.applyAnyway')}</Button>
    </>
  );
}

function Row({ update: u, on, shown, onMark, onShow, menu }) {
  const t = useT();
  const { facts } = useFacts();
  const { less } = u.difference;
  return (
    <li className={s.row} data-update={u.id} data-shown={shown} {...about(menu)}>
      <button type="button" role="checkbox" aria-checked={on} aria-label={`${t('multimedia.select')}: ${u.title}`} className={s.tick} onClick={() => onMark(!on)}><Tick state={on ? 'on' : 'off'} size={17} /></button>
      <button type="button" aria-current={shown || undefined} className={s.show} onClick={onShow}>
        {u.cover ? <Picture src={u.cover} className={s.cover} /> : <span className={s.cover}><Icon name="page" size={18} /></span>}
        <span className={s.text}>
          <span className={s.name}><b>{u.title}</b><DatabaseMark id={u.databaseId} size={12} /></span>
          <span className={s.facts} data-less={less}>{less && <Icon name="alert" size={13} label={t('updates.less.title')} />}<span title={facts(u.difference).join(' · ')}>{facts(u.difference).join(' · ')}</span></span>
          {u.modified && <span className={s.facts} data-modified=""><Icon name="edit" size={12} /><span>{t('sync.modifiedHere')}</span></span>}
        </span>
      </button>
    </li>
  );
}

/** How far fetching has got, one line for each platform. */
function Progress({ tasks }) {
  const t = useT();
  const text = useTaskText();
  return tasks.map((task) => (
    <div key={task.id} className={s.progress}>
      <span><span>{text.stage(task)}</span><span className="num">{task.processed} / {task.total}</span><IconButton icon="close" size="sm" label={t('tasks.cancel')} onClick={() => taskActions.cancel(task.id)} /></span>
      <ProgressBar value={task.processed} max={task.total || 1} indeterminate={task.state === 'queued' || !task.processed} />
    </div>
  ));
}

/** What was asked for and has no new version to look at: why not, or that there is none. */
function Others({ rounds, known, ready, onAgain }) {
  const t = useT();
  const text = useTaskText();
  const [open, setOpen] = useState(false);
  const { posts, running, ended, problems } = rounds;
  const failed = posts.filter((p) => problems.has(p.key)), done = new Set(ready.map(keyOf));
  const broken = ended.filter((task) => task.state === 'failed');
  // of a task that was given up nobody can say what it would have found
  const same = !known || ended.some((task) => task.state !== 'done') ? NONE : posts.filter((p) => !problems.has(p.key) && !done.has(p.key));
  const retry = failed.filter((p) => !['gone', 'noAccess'].includes(problems.get(p.key)));
  if (!failed.length && !broken.length && !same.length) return null;
  return (
    <div className={s.others}>
      {broken.map((task) => <p key={task.id} className={s.problem}><Icon name="alert" size={14} />{text.error(task)}</p>)}
      {failed.length > 0 && (
        <section>
          <h4>{t('updates.failed', { n: failed.length })}</h4>
          <ul>{failed.map((p) => <li key={p.key}><b>{p.title}</b><span>{text.reason(problems.get(p.key))}</span></li>)}</ul>
          {retry.length > 0 && <Button size="sm" icon="refresh" disabled={running.length > 0} onClick={() => onAgain(retry)}>{t('common.retry')}</Button>}
        </section>
      )}
      {same.length > 0 && (
        <section>
          <button type="button" aria-expanded={open} className={s.same} onClick={() => setOpen((v) => !v)}><Icon name="chevron-right" size={13} />{t('updates.same', { n: same.length })}</button>
          {open && <ul>{same.map((p) => <li key={p.key}><b>{p.title}</b></li>)}</ul>}
        </section>
      )}
    </div>
  );
}

/** There is nothing to look at: not yet, or nothing has come of it. */
function Outcome({ query, rounds, known, onAgain, onClose }) {
  const t = useT();
  const fmt = useFormat();
  const text = useTaskText();
  const { posts, running, ended, problems } = rounds;
  const one = posts.length === 1 ? posts[0] : null;
  if (query.error) return <div className={s.center}><Empty title={errorText(t, query.error)} action={<Button icon="refresh" onClick={query.refetch}>{t('common.retry')}</Button>} /></div>;
  if (running.length) return (
    <div className={s.center}>
      <div className={s.outcome} role="status">
        <Moon lit={0.5} turning size={54} className={s.moon} />
        <h3>{one ? t('updates.fetchingOne', { name: one.title }) : t('updates.fetching', { n: fmt.number(posts.length) })}</h3>
        <p>{t('updates.untilThen')}</p>
        {/* of a single post only what keeps it waiting is worth a word */}
        <div className={s.running}>{!one ? <Progress tasks={running} /> : ['queued', 'waiting'].includes(running[0].stage) && <p>{text.stage(running[0])}</p>}</div>
      </div>
    </div>
  );
  if (posts.length ? !known : !query.settled) return <div className={s.center} role="status" aria-label={t('common.loading')}><Spinner size={22} /></div>;
  const reason = one && problems.get(one.key), bad = ended.filter((task) => task.state !== 'done');
  if (posts.length && (problems.size || bad.length)) return (
    <div className={s.center}>
      <div className={s.outcome}>
        <Icon name={reason === 'gone' || reason === 'noAccess' ? 'cloud-off' : 'alert'} size={40} className={s.moon} />
        {one ? (
          <>
            <h3>{t('updates.failedOne', { name: one.title })}</h3>
            <p>{reason ? text.reason(reason) : bad[0].state === 'canceled' ? t('tasks.stages.canceled') : text.error(bad[0])}</p>
            {reason && <p>{t('updates.stays')}</p>}
          </>
        ) : <Others rounds={rounds} known={known} ready={NONE} onAgain={onAgain} />}
        {['gone', 'noAccess'].includes(reason) ? <Button onClick={onClose}>{t('common.close')}</Button> : (one || !problems.size) && <Button icon="refresh" onClick={() => onAgain(posts)}>{t('common.retry')}</Button>}
      </div>
    </div>
  );
  return (
    <div className={s.center}>
      <div className={s.outcome}>
        <Moon lit={1} size={54} className={s.moon} />
        <h3>{one ? t('updates.sameOne', { name: one.title }) : posts.length ? t('updates.allSame', { n: fmt.number(posts.length) }) : t('updates.none')}</h3>
        {posts.length > 0 && <p>{t('updates.sameHint')}</p>}
        <Button onClick={onClose}>{t('common.close')}</Button>
      </div>
    </div>
  );
}
