import { useState } from 'react';
import { storageActions, useLibraries } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import { PocketArt } from './PocketArt.jsx';
import { reasonText, refusal } from './words.js';
import s from './Recovery.module.css';

/** In place of the whole app while its primary library cannot be opened: nothing works without its settings. What can be done about it is all here. */
export function Recovery() {
  const t = useT();
  const { list, primary } = useLibraries();
  const [busy, setBusy] = useState(null);                 // 'retry' | 'choose' | the ID of a library
  const [problem, setProblem] = useState(null);
  const [picking, setPicking] = useState(false);
  // the page starts again by itself once there is a primary library
  const run = async (what, path, action) => {
    setBusy(what);
    setProblem(null);
    const { ok, error } = await action();
    setBusy(null);
    if (!ok) setProblem({ path, text: refusal(t, error, list) });
  };
  if (!primary) return null;
  const others = list.filter((l) => !l.primary && (l.available || l.problem === 'closed'));
  return (
    <main className={s.page}>
      <div className={s.box}>
        <PocketArt library={primary} />
        <h1>{t('libraries.recovery.title')}</h1>
        <p className={s.path}>{primary.path}</p>
        <p className={s.why} role="alert"><Icon name="alert" size={16} />{problem?.path === primary.path ? problem.text : reasonText(t, primary.problem)}</p>
        <div className={s.actions}>
          <Button variant="primary" size="lg" icon="refresh" loading={busy === 'retry'} disabled={!!busy} onClick={() => run('retry', primary.path, () => storageActions.open(primary.path))} data-autofocus>{t('common.retry')}</Button>
          <Button size="lg" icon="folder-open" loading={busy === 'choose'} disabled={!!busy} onClick={() => setPicking(true)}>{t('libraries.recovery.choose')}</Button>
        </div>
        {problem && problem.path !== primary.path && <p className={s.why} role="alert"><Icon name="alert" size={16} /><span><b>{problem.path}</b>{problem.text}</span></p>}
        {others.length > 0 && (
          <section className={s.others}>
            <h2>{t('libraries.recovery.other')}</h2>
            <ul>
              {others.map((l) => (
                <li key={l.id}>
                  <button type="button" disabled={!!busy} onClick={() => run(l.id, l.path, () => storageActions.promote(l.id))}>
                    <PocketArt library={{ ...l, available: true }} />
                    <span><b>{l.name}</b><small>{l.path}</small></span>
                    {busy === l.id ? <Spinner size={17} /> : <Icon name="arrow-right" size={17} />}
                  </button>
                </li>
              ))}
            </ul>
            <p className={s.hint}>{t('libraries.recovery.otherHint')}</p>
          </section>
        )}
      </div>
      <FolderPicker open={picking} onClose={() => setPicking(false)} kind="database" initialPath={primary.path} onPick={(path) => run('choose', path, () => storageActions.open(path))} />
    </main>
  );
}
