import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { storageActions, useLibraries, useLibraryContents, useSettings, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { toast, undoToast } from '../../components/feedback.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import { CopySettingsDialog, PromoteDialog, UnmountDialog } from './LibraryDialogs.jsx';
import { Moon, PocketArt } from './PocketArt.jsx';
import { reasonText, refusal } from './words.js';
import s from './LibrariesDialog.module.css';

/** Libraries are listed in the order they were made. It stays the same when another one becomes the primary one: only the moon moves. */
const byAge = (a, b) => (a.id < b.id ? -1 : 1);

/** The libraries that are open together: add one, take one out, and choose whose settings apply. */
export default function LibrariesDialog({ open, onClose }) {
  const t = useT();
  const libraries = useLibraries(), { list, primary, several } = libraries;
  const { defaultDbPath } = useSettings();
  const { data: contents } = useLibraryContents(open);
  const tasks = useTasks();
  const [busy, setBusy] = useState(null);                 // what is being done: 'add' | 'open' | the ID of a library
  const [problem, setProblem] = useState(null);           // { at: like busy, path, text }: why that could not be done
  const [picking, setPicking] = useState(null);           // the folder that is looked for: 'mount' | 'database'
  const [asking, setAsking] = useState(null);             // { what: 'promote' | 'unmount' | 'copy', library, tasks }
  const rows = useMemo(() => [...list].sort(byAge), [list]);
  const others = list.filter((l) => !l.primary && l.available);

  const run = async (at, path, action) => {
    setBusy(at);
    setProblem(null);
    const { ok, error } = await action();
    setBusy(null);
    if (!ok) setProblem({ at, path, text: refusal(t, error, list) });
    return ok;
  };
  const mount = (at, path, found) => run(at, path, () => storageActions.mount(path, { create: found && !found.library }));
  const unmount = async (library) => {
    if (!await run(library.id, library.path, () => storageActions.unmount(library.id)) || !library.available) return;
    // by then the window may be closed: that it could not be taken back is told where the message was
    const takeBack = async () => { const { ok, error } = await storageActions.mount(library.path); if (!ok) toast(refusal(t, error, list), { tone: 'warn' }); };
    undoToast(t('libraries.unmounted', { name: library.name }), { icon: 'libraries', label: t('common.undo'), onUndo: takeBack });
  };
  // What is at work there would be stopped, and what cannot be opened cannot be added again either: those are asked about
  const wantUnmount = (library) => {
    const at = tasks.filter((x) => (x.state === 'running' || x.state === 'queued') && x.libraries.includes(library.id)).length;
    if (at || !library.available) setAsking({ what: 'unmount', library, tasks: at }); else unmount(library);
  };
  const openInstead = async (path) => {
    if (await run('open', path, () => storageActions.open(path))) toast(t('libraries.switched'), { tone: 'ok', icon: 'libraries' });
  };
  const ask = (what, library) => setAsking({ what, library });
  const done = () => setAsking(null);

  return (
    <Dialog open={open} onClose={onClose} size="lg" title={t('libraries.title')}
      footer={<div className={s.foot}>
        <Button variant="quiet" size="sm" icon="folder-open" loading={busy === 'open'} disabled={!!busy} onClick={() => setPicking('database')}>{t('libraries.openOther')}</Button>
        {!list.some((l) => l.path.toLowerCase() === defaultDbPath?.toLowerCase()) && (
          <Button variant="quiet" size="sm" icon="undo" disabled={!!busy} onClick={() => openInstead(defaultDbPath)}>{t('libraries.openDefault')}</Button>
        )}
        {others.length > 0 && <Button variant="quiet" size="sm" icon="sliders" disabled={!!busy} onClick={() => ask('copy')}>{t('libraries.copy.title')}</Button>}
      </div>}>
      <p className={s.intro}>{t(several ? 'libraries.about' : 'libraries.aboutOne')}</p>
      {problem?.at === 'open' && <Problem {...problem} />}
      <Rows moonAt={primary?.available ? primary.id : null}>
        {rows.map((l) => (
          <Row key={l.id || l.path} library={l} several={several} content={contents?.get(l.id)} busy={busy} problem={problem?.at === l.id ? problem : null}
            onRetry={() => mount(l.id, l.path)} onPromote={() => ask('promote', l)} onUnmount={() => wantUnmount(l)} />
        ))}
        <li>
          <button type="button" className={s.add} disabled={!!busy} onClick={() => setPicking('mount')}>
            <PocketArt empty />
            <span className={s.text}>
              <span className={s.name}>{t('libraries.add')}</span>
              <span className={s.meta}>{t(busy === 'add' ? 'libraries.adding' : 'libraries.addHint')}</span>
            </span>
          </button>
          {problem?.at === 'add' && <Problem {...problem} />}
        </li>
      </Rows>
      <FolderPicker open={!!picking} onClose={() => setPicking(null)} kind={picking ?? 'mount'} initialPath={picking === 'database' ? primary?.path : undefined}
        onPick={(path, found) => (picking === 'mount' ? mount('add', path, found) : openInstead(path))} />
      <PromoteDialog library={asking?.what === 'promote' ? asking.library : null} from={primary} onClose={done} />
      <UnmountDialog library={asking?.what === 'unmount' ? asking.library : null} tasks={asking?.tasks} onClose={done} onConfirm={(l) => { done(); unmount(l); }} />
      <CopySettingsDialog open={asking?.what === 'copy'} onClose={done} />
    </Dialog>
  );
}

const Problem = ({ path, text }) => <p className={s.problem} role="alert"><Icon name="alert" size={15} /><span><b>{path}</b>{text}</span></p>;

/** moonAt: the library that has the moon. When that is another one, the moon leaves the one pocket and settles in the other. */
function Rows({ moonAt, children }) {
  const box = useRef(null), moon = useRef(null), was = useRef(null);
  useLayoutEffect(() => {
    const place = () => {
      const y = (moonAt && box.current.querySelector(`[data-id="${CSS.escape(moonAt)}"] [data-pocket-art]`)?.offsetTop) ?? null;
      if (y != null) moon.current.style.translate = `0 ${y}px`;
      return y;
    };
    const from = was.current, y = place();
    was.current = { at: moonAt, y };
    if (from?.at && moonAt && from.at !== moonAt && !calm()) {
      const step = (at, rise, turn) => ({ translate: `0 ${at - rise}px`, rotate: `${turn}deg` });
      moon.current.animate([step(from.y, 0, 0), step(from.y, 20, -14), step(y, 20, 14), step(y, 0, 0)], { duration: 1150, easing: 'cubic-bezier(0.45, 0, 0.2, 1)' });
    }
    const ro = new ResizeObserver(() => { was.current.y = place(); });
    ro.observe(box.current);
    return () => ro.disconnect();
  });
  return <ul ref={box} className={s.rows}>{moonAt && <Moon ref={moon} size={24} className={s.moon} />}{children}</ul>;
}

function Row({ library: l, several, content, busy, problem, onRetry, onPromote, onUnmount }) {
  const t = useT();
  const fmt = useFormat();
  const faces = content?.faces.slice(0, l.primary ? 2 : 3);
  return (
    <li className={s.row} data-id={l.id}>
      <span data-pocket-art=""><PocketArt library={l} faces={faces} /></span>
      <div className={s.text}>
        <span className={s.name}>{l.name}{several && l.primary && <small>{t('libraries.primary')}</small>}</span>
        <span className={s.path}>{l.path}</span>
        {l.available ? (
          <span className={`${s.meta} num`}>
            <span>{content ? t('libraries.contains', { authors: fmt.number(content.authors), posts: fmt.number(content.posts), size: fmt.bytes(content.bytes) }) : '\u00a0'}</span>
            {l.free != null && <span>{t('libraries.free', { size: fmt.bytes(l.free) })}</span>}
          </span>
        ) : <span className={s.off}><Icon name="alert" size={14} />{problem?.text ?? reasonText(t, l.problem)}</span>}
        {l.available && problem && <Problem {...problem} />}
      </div>
      {!l.primary && (
        <div className={s.actions}>
          {l.available ? <Button size="sm" disabled={!!busy} onClick={onPromote}>{t('libraries.promote')}</Button>
            : <Button size="sm" icon="refresh" loading={busy === l.id} disabled={!!busy} onClick={onRetry}>{t('libraries.mountAgain')}</Button>}
          <Button size="sm" variant="ghost" loading={l.available && busy === l.id} disabled={!!busy} onClick={onUnmount}>{t(l.available ? 'libraries.unmount' : 'common.remove')}</Button>
        </div>
      )}
    </li>
  );
}
