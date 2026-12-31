import { useEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { taskActions, useIndexing, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useHoursAgo } from './hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { Sheet } from '../../components/overlay.jsx';
import { ProgressBar } from '../../components/feedback.jsx';
import { PostsPane } from './PostsPane.jsx';
import { AutoPane } from './AutoPane.jsx';
import { ModelLists } from './ModelLists.jsx';
import { GpuPane, shortName } from './GpuPane.jsx';
import { Sky } from './Sky.jsx';
import s from './IndexSheet.module.css';

const PARTS = [['posts', 'index'], ['auto', 'bolt'], ['models', 'chip'], ['gpu', 'gpu']];

/**
 * Indexing: what is indexed and what is not, the rules that see to it by themselves, the models that do it, and the
 * graphics card it can run on. Each part of the list on the left says how it stands.
 * part: which one to open · authorId, postId: the posts to start from · filter: a status to list · pick: start with
 * everything that is not indexed chosen
 */
export default function IndexSheet({ open, onClose, part = 'posts', nonce, ...start }) {
  const t = useT();
  const [current, setCurrent] = useState(part);
  useEffect(() => { if (open) setCurrent(part); }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps
  // the link that leads there goes with the part it is in, so the focus moves on to the list of parts
  const rail = useRef(null);
  const toModels = () => { flushSync(() => setCurrent('models')); rail.current.querySelector('[data-on="true"]').focus(); };
  return (
    <Sheet open={open} onClose={onClose} label={t('indexing.title')}>
      <div className={s.sheet}>
        <Rail ref={rail} current={current} onPick={setCurrent} />
        <header className={s.head}>
          <h2 key={current} className={`${s.title} kai`}>{t(`indexing.parts.${current}`)}</h2>
          <IconButton icon="close" label={t('common.close')} onClick={onClose} />
        </header>
        <div className={s.main}>
          {/* the posts stay as they are while another part is open: what was chosen there is still chosen on the way back */}
          <PostsPane key={nonce} hidden={current !== 'posts'} start={start} onModels={toModels} />
          {current === 'auto' && <AutoPane onModels={toModels} />}
          {current === 'models' && <section className={s.page}><ModelLists /></section>}
          {current === 'gpu' && <GpuPane />}
        </div>
      </div>
    </Sheet>
  );
}

function Rail({ ref, current, onPick }) {
  const t = useT();
  const fmt = useFormat();
  const { ready, unindexed, pending, coverage, settings: { auto, remindersOff }, gpu, lastIndexedAt } = useIndexing();
  // on a phone the parts are a row that scrolls: keep the open one in it
  useEffect(() => {
    const el = ref.current, on = el.querySelector('[data-on="true"]');
    el.scrollTo({ left: on.offsetLeft - (el.clientWidth - on.offsetWidth) / 2, behavior: 'smooth' });
  }, [ref, current]);
  // several databases are indexed one after the other: here that is one piece of work
  const runs = [...Map.groupBy(useTasks().filter((x) => x.type === 'index' && (x.state === 'running' || x.state === 'queued')), (x) => x.databaseId).values()].map(([first]) => first);
  const now = runs.find((x) => x.state === 'running') ?? runs[0], total = (key) => runs.reduce((n, x) => n + (x[key] ?? 0), 0);
  const task = now && { stage: now.stage, processed: total('processed'), total: total('total'), cancelable: runs.some((x) => x.cancelable) };
  const ago = useHoursAgo(lastIndexedAt);

  const on = Object.values(auto.rules).filter((r) => auto.enabled && r.on);
  const reminds = !remindersOff && on.some((r) => r.remind), works = on.some((r) => r.background);
  const card = gpu.cards.find((c) => gpu.devices.includes(c.id));
  // [how it stands, 'todo' | 'stale' | 'ok' | 'warn' for a dot]
  const says = {
    posts: !coverage.posts.total ? [t('indexing.rail.noPosts')] : unindexed ? [t('indexing.rail.notIndexed', { n: fmt.number(unindexed) }), 'todo'] : pending ? [t('indexing.rail.pending'), 'stale'] : [t('indexing.rail.allIndexed'), 'ok'],
    auto: [t(`indexing.rail.${works ? (reminds ? 'both' : 'background') : reminds ? 'reminds' : 'off'}`)],
    models: ready.text || ready.image ? [t(`indexing.rail.${ready.text && ready.image ? 'bothModels' : ready.text ? 'textModel' : 'imageModel'}`)] : [t('indexing.noModel'), 'warn'],
    gpu: gpu.enabled && gpu.ready && card ? [shortName(card), 'ok'] : [t(`indexing.rail.${gpu.ready ? 'off' : 'notSetUp'}`)],
  };
  return (
    <nav className={s.rail} aria-label={t('indexing.title')}>
      <Sky total={coverage.posts.total} indexed={coverage.posts.indexed} queued={task ? Math.min(task.total - task.processed, unindexed) : 0} />
      <p className={`${s.name} kai`}><Icon name="index" size={20} />{t('indexing.title')}</p>
      <ul ref={ref}>
        {PARTS.map(([id, icon]) => (
          <li key={id}>
            <button type="button" className={s.item} data-on={current === id} aria-current={current === id ? 'page' : undefined} onClick={() => onPick(id)}>
              <span className={s.itemIcon}><Icon name={icon} size={17} /></span>
              <span className={s.itemText}>
                <span className={s.itemName}>{t(`indexing.parts.${id}`)}</span>
                <span className={`${s.itemState} num`}>{says[id][1] && <i data-tone={says[id][1]} />}{says[id][0]}</span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      <div className={s.foot}>
        {task ? (
          <div className={s.running}>
            <div className={s.runningHead}>
              <span>{t(`tasks.stages.${task.stage}`)}</span>
              <IconButton icon="close" size="sm" label={t('tasks.cancel')} disabled={!task.cancelable} onClick={() => { for (const x of runs) if (x.cancelable) taskActions.cancel(x.id); }} />
            </div>
            <ProgressBar value={task.processed} max={task.total} indeterminate={task.stage === 'queued' || task.stage === 'loading-model'} />
            <span className={`${s.count} num`}>{fmt.number(task.processed)} / {fmt.number(task.total)}</span>
          </div>
        ) : (
          <span className={`${s.last} num`}><Icon name="clock" size={14} />{lastIndexedAt ? t('indexing.lastIndexed', { time: ago }) : t('indexing.never')}</span>
        )}
      </div>
    </nav>
  );
}
