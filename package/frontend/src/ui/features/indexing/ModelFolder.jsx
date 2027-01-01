import { useRef, useState } from 'react';
import { indexActions, useIndexing, useIsIndexing, useSettings } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import s from './ModelFolder.module.css';

const ready = (models) => models.filter((m) => m.state === 'ready');

/**
 * Where the models are kept, and keeping them somewhere else. The models themselves stay where they are, and what is in the new folder can be used at once.
 * → path · count: how many are there, in words · room: how much is left on that drive, or lost: that the folder cannot be found, or waits: what has to end before it can be changed
 *   busy · choose(): look for another folder; button: a ref for what does that · reset: back to the one beside PostPock, null while it is that one
 *   below: what came of it, for under all this. It has the window to look for a folder in it as well
 */
export function useModelFolder() {
  const t = useT();
  const fmt = useFormat();
  const { modelFolder: { path, free }, models } = useIndexing(), { defaultModelFolder } = useSettings();
  const indexing = useIsIndexing(), { open } = useOverlays();
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState(null);               // { path, error }: it could not be changed to that one · { path, n, until }: n were left behind there, which is said until as many are here
  const button = useRef(null);
  const here = ready(models).length, lost = free == null;
  // an index run would end with the change, as the models it uses go away
  const waits = models.some((m) => m.state === 'downloading') ? 'downloading' : indexing ? 'indexing' : null;
  const change = async (to, back) => {
    if (busy) return;
    setBusy(true);
    setNote(null);
    const { ok, error, models: there } = await indexActions.changeModelFolder(to);
    setBusy(false);
    // the button that was pressed may have gone with it: the keyboard stays here
    if (document.activeElement === document.body) button.current?.focus({ preventScroll: true });
    if (error) setNote({ path: to, error });
    if (!ok) return;
    if (here && !back) setNote({ path, n: here, until: here + ready(there).length });
    // with other models in use, what was indexed with those from before has to be indexed again
    const n = there.some((m) => m.inUse && !models.find((x) => x.id === m.id).inUse) && await indexActions.leftToDo();
    if (n) toast(t('indexing.models.folder.others', { n: fmt.number(n) }), { icon: 'chip', duration: 7000, action: { label: t('search.goIndex'), onClick: () => open('index', { pick: true }) } });
  };
  return {
    path, busy, button,
    count: here ? t('indexing.models.folder.count', { n: here }) : t('indexing.models.folder.none'),
    room: !lost && t('databases.free', { size: fmt.bytes(free) }),
    lost: lost && t('indexing.models.folder.lost'),
    waits: waits && t(`indexing.models.folder.${waits}`),
    choose: () => { if (!busy) setPicking(true); },
    reset: defaultModelFolder.toLowerCase() === path.toLowerCase() ? null : () => change(defaultModelFolder),
    below: (
      <>
        {note && !(here >= note.until) && (
          <p className={s.note} data-tone={note.error && 'warn'} role={note.error ? 'alert' : 'status'}>
            <Icon name={note.error ? 'alert' : 'info'} size={15} />
            {note.error ? <span><b>{note.path}</b>{errorText(t, note.error)}</span> : (
              <span>
                {t(`indexing.models.folder.${here || lost ? 'left' : 'leftEmpty'}`, note)}{' '}
                <button type="button" disabled={!!waits} onClick={() => change(note.path, true)}>{t('indexing.models.folder.back')}</button>
              </span>
            )}
          </p>
        )}
        <FolderPicker open={picking} onClose={() => setPicking(false)} kind="models" initialPath={path} onPick={(to) => change(to)} />
      </>
    ),
  };
}

/** The folder on the index page, over the lists of what is in it. */
export function ModelFolder() {
  const t = useT();
  const { models } = useIndexing();
  const { path, count, room, lost, waits, busy, button, choose, reset, below } = useModelFolder();
  return (
    <section className={s.folder}>
      <FolderArt models={ready(models)} lost={!!lost} />
      <div className={s.text}>
        <h3 className={s.title}>{t('indexing.models.folder.title')}</h3>
        <p className={s.path}>{path}</p>
        <p className={`${s.meta} num`} data-tone={lost && 'warn'} role="status">{lost || waits || `${count} · ${room}`}</p>
      </div>
      <div className={s.actions}>
        {reset && <Button variant="ghost" size="sm" icon="undo" disabled={!!waits} onClick={reset}>{t('indexing.models.folder.reset')}</Button>}
        <Button ref={button} size="sm" icon="folder-open" loading={busy} disabled={!!waits} onClick={choose}>{t('indexing.models.folder.change')}</Button>
      </div>
      {below}
    </section>
  );
}

/** A folder with a card in it for each model that is there. Those in use are lit; without its drive it is only dashed. */
function FolderArt({ models, lost }) {
  const MOST = 5, shown = models.slice(0, MOST);
  return (
    <svg className={s.art} viewBox="0 0 88 60" data-lost={lost} aria-hidden="true">
      <path d="M12 50V16a3.5 3.5 0 0 1 3.5-3.5H29a3 3 0 0 1 2.2 1L35.5 18H69a3.5 3.5 0 0 1 3.5 3.5V26" />
      {Array.from({ length: MOST }, (_, i) => (
        <g key={i} className={s.card} data-in={i < shown.length} data-lit={!!shown[i]?.inUse} style={{ '--i': i, '--turn': `${(i - (MOST - 1) / 2) * 2.5}deg` }}>
          <rect x={18 + i * 10} y="9" width="14" height="30" rx="2" />
          <path d={`M${21.5 + i * 10} 14.5h7M${21.5 + i * 10} 18.5h4`} />
        </g>
      ))}
      <path className={s.front} d="M12 50 19.2 29.3A3.5 3.5 0 0 1 22.5 27H78a2.5 2.5 0 0 1 2.4 3.3L74.2 49a3.5 3.5 0 0 1-3.3 2.4H13.5A1.5 1.5 0 0 1 12 50Z" />
    </svg>
  );
}
