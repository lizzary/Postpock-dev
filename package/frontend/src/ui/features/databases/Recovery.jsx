import { useState } from 'react';
import { storageActions, useAccess, useDatabases, useSettings } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import { Books, SOME } from './Books.jsx';
import { useReasons } from './words.js';
import s from './Recovery.module.css';

/**
 * In place of the whole app while its primary database cannot be opened: nothing works without its settings. What can be done about it is all here. One that
 * needs a newer PostPock is there and well, so then it is all about the update.
 */
export function Recovery() {
  const t = useT();
  const why = useReasons();
  const { list, primary } = useDatabases(), { version } = useSettings(), { local } = useAccess();
  const [busy, setBusy] = useState(null);                 // 'retry' | 'choose' | the ID of a database
  const [problem, setProblem] = useState(null);
  const [picking, setPicking] = useState(false);
  // the page starts again by itself once there is a primary database
  const run = async (what, path, action) => {
    setBusy(what);
    setProblem(null);
    const { ok, error } = await action();
    setBusy(null);
    if (!ok) setProblem({ path, text: why.refusal(error) });
  };
  if (!primary) return null;
  const others = list.filter((d) => !d.primary && (d.available || d.problem === 'closed')), { needs } = primary;
  return (
    <main className={s.page}>
      <div className={s.box}>
        <Books database={primary} pose="lying" size={needs ? 136 : 112} rank={0} />
        <h1>{t(needs ? 'databases.recovery.update' : 'databases.recovery.title')}</h1>
        <p className={s.path}>{primary.path}</p>
        {needs ? (
          <div className={s.update} role="alert">
            <p>{t('databases.recovery.needs', { found: needs, version })}</p>
            <p>{t(local ? 'databases.recovery.then' : 'databases.recovery.thenThere')}</p>
          </div>
        ) : <p className={s.why} role="alert"><Icon name="alert" size={16} />{problem?.path === primary.path ? problem.text : why.of(primary)}</p>}
        <div className={s.actions}>
          {/* trying again would only help with another PostPock, and that one starts by itself */}
          {!needs && <Button variant="primary" size="lg" icon="refresh" loading={busy === 'retry'} disabled={!!busy} onClick={() => run('retry', primary.path, () => storageActions.open(primary.path))} data-autofocus>{t('common.retry')}</Button>}
          <Button size="lg" icon="folder-open" loading={busy === 'choose'} disabled={!!busy} onClick={() => setPicking(true)}>{t('databases.recovery.choose')}</Button>
        </div>
        {problem && problem.path !== primary.path && <p className={s.why} role="alert"><Icon name="alert" size={16} /><span><b>{problem.path}</b>{problem.text}</span></p>}
        {others.length > 0 && (
          <section className={s.others}>
            <h2>{t('databases.recovery.other')}</h2>
            <ul>
              {others.map((d) => (
                <li key={d.id}>
                  <button type="button" disabled={!!busy} onClick={() => run(d.id, d.path, () => storageActions.promote(d.id))}>
                    <Books database={{ ...d, available: true }} authors={SOME} size={44} />
                    <span className={s.names}><b>{d.name}</b><small>{d.path}</small></span>
                    {busy === d.id ? <Spinner size={17} /> : <Icon name="arrow-right" size={17} />}
                  </button>
                </li>
              ))}
            </ul>
            <p className={s.hint}>{t(needs ? 'databases.recovery.otherUpdate' : 'databases.recovery.otherHint')}</p>
          </section>
        )}
      </div>
      <FolderPicker open={picking} onClose={() => setPicking(false)} kind="database" initialPath={primary.path} onPick={(path) => run('choose', path, () => storageActions.open(path))} />
    </main>
  );
}
