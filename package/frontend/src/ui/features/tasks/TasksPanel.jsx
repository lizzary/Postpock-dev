import { useConnections, useTasks, taskActions } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { connectionError, errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { ProgressBar, toast } from '../../components/feedback.jsx';
import { DatabaseMark, DatabaseTag } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import s from './TasksPanel.module.css';

const TYPE_ICON = {
  ingest: 'edit', import: 'import', 'snapshot-create': 'snapshot', 'snapshot-load': 'snapshot', 'gpu-install': 'download', 'gpu-check': 'gpu', 'gpu-remove': 'trash',
  'post-list': 'fetch-list', sync: 'sync', 'update-fetch': 'changes', export: 'export', 'snapshot-export': 'export', 'snapshot-import': 'import',
  index: 'index', 'model-download': 'download',
};
const INDEX_STAGES = new Set(['loading-model', 'indexing-text', 'indexing-images']);

export function useTaskText() {
  const t = useT();
  const fmt = useFormat();
  const conns = useConnections();
  const platformName = (id) => conns.find((c) => c.platformId === id)?.name ?? id;
  const stage = ({ stage, listed, resumeAt }) => {
    if (stage === 'waiting' && resumeAt) return t('tasks.resume', { time: fmt.time(resumeAt) });
    const label = t(`tasks.stages.${stage}`);
    return stage === 'listing' && listed ? label + ' · ' + t('tasks.listed', { n: fmt.number(listed) }) : label;
  };
  const reason = (code, platform) => {
    const key = 'tasks.errors.' + code;
    const message = t(key, { platform });
    if (message !== key) return message;
    return platform ? connectionError(t, code, platform) : errorText(t, { code });
  };
  return {
    stage, reason,
    scope: (task) => {
      const [first] = task.authors;
      if (!first) return task.label ?? platformName(task.platformId) ?? '';
      return task.authors.length > 1 ? t('tasks.scope.many', { name: first.name, n: task.authors.length }) : t('tasks.scope.one', { name: first.name });
    },
    result: (task) => {
      const r = task.result;
      if (!r || task.type === 'ingest') return t(task.type === 'ingest' ? 'tasks.saved' : 'tasks.stages.done');
      if (['post-list', 'sync', 'update-fetch'].includes(task.type)) {
        const parts = { unavailable: 'unavailable', ignored: 'ignored', skipped: 'skipped', hidden: 'hidden', missing: 'missing', failed: 'syncFailed' };
        return t('tasks.result.' + task.type, r) + Object.entries(parts)
          .filter(([key]) => r[key]).map(([, label]) => t('tasks.result.' + label, r)).join('');
      }
      if (task.type === 'export') return r.posts ? `${t('author.postCount', { n: fmt.number(r.posts) })} · ${fmt.bytes(r.bytes)}` : t('tasks.result.export', { files: fmt.number(r.files), size: fmt.bytes(r.bytes) });
      if (task.type === 'import') return t('tasks.result.import', r) + (r.failed ? t('tasks.result.importFailed', r) : '');
      if (task.type === 'index') return t('tasks.indexed', r) + (r.failed ? t('tasks.result.indexFailed', r) : '');
      if (task.type.startsWith('snapshot-')) return t('tasks.snapshots', { n: r.snapshots });
      if (task.unit === 'bytes') return fmt.bytes(r.bytes ?? task.processed);
      return t('tasks.stages.done');
    },
    error: (task) => {
      if (task.type === 'import' && task.result?.failed) return t('import.failed', { n: fmt.number(task.result.failed) });
      if (task.missingBytes) return t('tasks.needSpace', { size: fmt.bytes(task.missingBytes) });
      if (task.resumeAt && task.error?.code === 'rateLimited') return t('tasks.resume', { time: fmt.time(task.resumeAt) });
      if (task.type.startsWith('snapshot-')) return errorText(t, { code: task.error?.code, details: task });
      return reason(task.error?.code, platformName(task.platformId));
    },
    issues: (task) => task.issues?.map(({ authorId, remoteId, reason: code }) => [
      task.authors.find((a) => a.id === authorId)?.name, remoteId, reason(code, platformName(task.platformId)),
    ].filter(Boolean).join(' · ')).join('\n'),
  };
}

/** onLeave(): puts away what it is in, before a window is opened from here */
export function TasksPanel({ onLeave }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const tasks = useTasks();
  const text = useTaskText();
  const running = tasks.filter((x) => x.state === 'running');
  const queued = tasks.filter((x) => x.state === 'queued');
  const history = tasks.filter((x) => ['done', 'failed', 'canceled'].includes(x.state));

  const clear = async () => { if (await taskActions.clearHistory()) toast(t('tasks.cleared'), { tone: 'ok' }); };
  const save = (id) => Object.assign(document.createElement('a'), { href: taskActions.archive(id), download: '' }).click();

  const amount = (task) => (task.unit === 'bytes' ? fmt.bytes(task.processed) : task.unit === 'authors' ? t('home.authors', { n: fmt.number(task.processed) }) : fmt.number(task.processed));
  const row = (task, i) => (
    <li key={task.id} className={s.task} data-state={task.state} data-type={task.type}>
      <span className={s.typeIcon}><Icon name={TYPE_ICON[task.type]} size={17} /></span>
      <div className={s.body} title={text.issues(task)}>
        <div className={s.line}>
          <span className={s.type}>{t(`tasks.types.${task.type}`)}</span>
          <span className={s.scope}>
            {task.authors.length > 0 && <span className={s.avStack}>{task.authors.slice(0, 3).map((a) => <Avatar key={a.id} src={a.avatar} name={a.name} size={16} className={s.miniAv} />)}</span>}
            <span className={s.scopeText}>{text.scope(task)}</span>
          </span>
          {task.databases.length > 1 ? <span className={s.databases}>{task.databases.map((id) => <DatabaseMark key={id} id={id} size={12} />)}</span> : <DatabaseTag id={task.databases[0]} className={s.databases} />}
        </div>
        {task.state === 'running' && (
          <>
            <div className={s.meta}>
              <span className={s.stage}>{text.stage(task)}</span>
              {task.total > 0 ? <span className="num">{amount(task)} / {amount({ ...task, processed: task.total })}</span> : task.processed > 0 && <span className="num">{amount(task)}</span>}
            </div>
            <ProgressBar value={task.processed} max={task.total || 1} indeterminate={!task.total || task.stage === 'loading-model'} className={s.bar} />
          </>
        )}
        {task.state === 'queued' && <div className={s.meta}><span>{t('tasks.stages.queued')}</span><span>{t('tasks.positions', { n: task.queue || i + 1 })}</span></div>}
        {task.state === 'done' && <div className={s.meta}><span className={s.result}>{text.result(task)}</span><span className={s.time}>{fmt.relative(task.finishedAt)}</span></div>}
        {task.state === 'failed' && <div className={s.meta}><span className={s.error}><Icon name="alert" size={13} />{task.error ? text.error(task) : t('tasks.stages.failed')}</span><span className={s.time}>{fmt.relative(task.finishedAt)}</span></div>}
        {task.state === 'canceled' && <div className={s.meta}><span>{t('tasks.stages.canceled')}</span><span className={s.time}>{fmt.relative(task.finishedAt)}</span></div>}
      </div>
      {task.cancelable && (task.type !== 'ingest' || INDEX_STAGES.has(task.stage)) && (
        <IconButton icon="close" size="sm" label={t(task.type === 'ingest' ? 'tasks.skip' : 'tasks.cancel')} className={s.cancel} onClick={() => taskActions.cancel(task.id)} />
      )}
      {/* Completed export plans can be downloaded again until history is cleared. */}
      {task.archive && <IconButton icon="download" size="sm" label={t('common.download')} className={s.save} onClick={() => save(task.id)} />}
      {task.type === 'update-fetch' && task.finishedAt && task.result?.ready > 0 && <IconButton icon="changes" size="sm" label={t('updates.title')} className={s.save} onClick={() => { onLeave(); open('updates'); }} />}
      {task.finishedAt && task.imports?.some((x) => x.reason) && <IconButton icon="info" size="sm" label={t('import.result')} className={s.save} onClick={() => { onLeave(); open('importResult', { taskId: task.id }); }} />}
    </li>
  );

  return (
    <div className={s.panel}>
      <header className={s.head}>
        <h3 className={s.title}>{t('tasks.title')}</h3>
        <Button variant="ghost" size="sm" icon="trash" disabled={!history.length} onClick={clear}>{t('tasks.clearHistory')}</Button>
      </header>
      <div className={s.scroll}>
        {!tasks.length && <div className={s.empty}><Icon name="check-circle" size={22} />{t('tasks.empty')}</div>}
        {running.length > 0 && <section><h4 className={s.section}>{t('tasks.running')}</h4><ul>{running.map(row)}</ul></section>}
        {queued.length > 0 && <section><h4 className={s.section}>{t('tasks.queued')}</h4><ul>{queued.map(row)}</ul></section>}
        {history.length > 0 && <section><h4 className={s.section}>{t('tasks.history')}</h4><ul>{history.map(row)}</ul></section>}
      </div>
    </div>
  );
}
