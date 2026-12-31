import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { mediaActions, useDatabaseOf, useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { indexError } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { usePull } from '../../lib/usePull.js';
import { IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { MomentFlag } from '../../components/moment.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { useEscape } from '../../components/overlay.jsx';
import s from './Details.module.css';

/**
 * Everything that is known about a file, and its notes; on a phone it comes up from below, under the picture. found: the
 * moment of the note it was opened for · onHot(id): a note is pointed at · onNote, onEdit, onRemove: with the note ·
 * onLeave: another window is opened from here
 */
export function Details({ open, item, found, onHot, onClose, onLeave, onNote, onEdit, onRemove }) {
  const t = useT();
  const kept = useRef(item);                       // while the panel goes, and until the next file is read
  if (item) kept.current = item;
  const f = kept.current;
  const panel = useRef(null), narrow = useNarrow(), pull = usePull(panel, onClose, narrow);
  useLayoutEffect(() => { if (open) { panel.current.style.translate = ''; panel.current.scrollTop = 0; } }, [open]);
  useEscape(open && narrow, onClose);
  return (
    <aside ref={panel} className={s.panel} data-open={open} inert={!open || undefined} aria-label={t('lightbox.details')} data-scrolls="">
      <header className={s.head} {...pull}><h2>{t('lightbox.details')}</h2><IconButton icon="close" size="sm" tone="art" label={t('common.close')} className={s.close} onClick={onClose} /></header>
      {f && <Facts f={f} onLeave={onLeave} />}
      {f && <Notes f={f} found={open ? found : undefined} onHot={onHot} onNote={onNote} onEdit={onEdit} onRemove={onRemove} />}
    </aside>
  );
}

function Facts({ f, onLeave }) {
  const t = useT();
  const fmt = useFormat();
  const database = useDatabaseOf(f.author.databaseId);
  const facts = [
    ['platform', <Link to={paths.multimedia({ platformId: f.platform.id })} className={s.link}><PlatformMark platform={f.platform} size={18} />{f.platform.name}</Link>],
    ['author', <Link to={paths.author(f.author.id)} className={s.link}><Avatar src={f.author.avatar} name={f.author.name} size={20} />{f.author.name}</Link>],
    ['database', database && <DatabaseTag id={database.id} />],
    ['post', <Link to={paths.post(f.post.id)} className={s.link}>{f.post.title}</Link>],
    ['name', <span className={s.name}>{f.name}.{f.ext}</span>],
    ['resolution', f.width && f.height ? `${f.width} × ${f.height}` : null],
    ['duration', f.duration ? fmt.duration(f.duration) : null],
    ['size', fmt.bytes(f.size)],
    ['saved', fmt.dateTime(f.savedAt)],
    ['index', (f.index || f.kind === 'video') && <IndexFact f={f} onLeave={onLeave} />],
  ];
  return <dl className={`${s.facts} num`}>{facts.map(([k, value]) => value && <div key={k}><dt>{t(`lightbox.facts.${k}`)}</dt><dd>{value}</dd></div>)}</dl>;
}

const TODO = ['stale', 'none', 'failed'];    // what is left to do, the most pressing first
/**
 * How a file stands in the indexes, and the way to bring it up to date. It can be in two of them: with its picture, or the
 * frames of a video, and with what is written in its notes. Where these are not in the same state there is a line for each.
 * One that has no model says so.
 */
function IndexFact({ f, onLeave }) {
  const t = useT();
  const { ready } = useIndexing();
  const { open } = useOverlays();
  const [busy, setBusy] = useState(false);
  // without a model there is nothing to be done about the frames of a video, and so they are not in its index
  const rows = [['image', f.index?.image ?? (f.kind === 'video' ? { state: 'none' } : null)], ['text', f.index?.text]].filter(([, x]) => x);
  const lost = (kind, state) => !ready[kind] && state !== 'indexed', [[, first]] = rows;
  const alike = rows.every(([kind, x]) => x.state === first.state && x.error === first.error && !lost(kind, x.state));
  const todo = rows.filter(([kind, { state }]) => ready[kind] && TODO.includes(state)).map(([, { state }]) => state);
  const start = async () => {
    setBusy(true);
    const result = await mediaActions.submitIndex([f.id]).catch(() => null);
    setBusy(false);
    if (result) toast(t(result.accepted ? 'indexing.fileStarted' : 'indexing.nothingToDo'), result.accepted ? { tone: 'ok', icon: 'index' } : { tone: 'warn' });
  };
  const line = ([kind, { state, error }]) => {
    const off = lost(kind, state);
    return (
      <p key={kind} data-state={off ? 'off' : state}>
        <i />{!alike && rows.length > 1 && <b>{t(`indexing.kinds.${kind === 'image' && f.kind === 'video' ? 'video' : kind}`)}</b>}
        {off ? t(`indexing.needs.${kind}`) : state === 'failed' && error ? indexError(t, error) : t(`indexing.states.${state}`)}
        {off && <button type="button" onClick={() => { onLeave(); open('index', { part: 'models' }); }}>{t('indexing.chooseModel')}</button>}
      </p>
    );
  };
  // what would be possible with a model comes after what can be done now
  return (
    <div className={s.index}>
      {(alike ? rows.slice(0, 1) : rows.filter(([kind, { state }]) => !lost(kind, state))).map(line)}
      {todo.length > 0 && <button type="button" className={s.update} disabled={busy} onClick={start}>{t(`indexing.act.${TODO.find((x) => todo.includes(x))}`)}</button>}
      {rows.filter(([kind, { state }]) => lost(kind, state)).map(line)}
    </div>
  );
}

/**
 * The notes of a file. In a video each has the picture of its moment, as soon as that is indexed; until then its place is
 * kept, and where there is no model for pictures only the time is there.
 */
function Notes({ f, found, onHot, onNote, onEdit, onRemove }) {
  const t = useT();
  const fmt = useFormat();
  const { ready } = useIndexing();
  const timed = f.kind !== 'image', framed = f.kind === 'video' && (!!ready.image || f.notes.some((n) => n.frame));
  const list = useRef(null);
  // only the panel is scrolled: scrollIntoView() would move the lightbox too, as long as the panel is still coming in
  useEffect(() => {
    const el = list.current.querySelector('[data-found]'), panel = list.current.closest('aside');
    const below = el && el.getBoundingClientRect().bottom + 16 - panel.getBoundingClientRect().bottom;
    if (below > 0) panel.scrollBy({ top: below, behavior: calm() ? 'auto' : 'smooth' });
  }, [found]);
  return (
    <section className={s.notes} data-still={!timed}>
      <h3>{t('notes.title')}{f.notes.length > 0 && <span className="num">{f.notes.length}</span>}</h3>
      {!f.notes.length && <p className={s.none}>{t('notes.none')}</p>}
      <ol ref={list} onPointerLeave={() => onHot(null)} onBlur={() => onHot(null)}>
        {f.notes.map((n, i) => (
          <li key={n.id} className={s.note} data-found={(timed && n.at === found) || undefined} onPointerEnter={() => onHot(n.id)}>
            <button type="button" className={s.go} data-framed={framed} onClick={() => onNote(n)} onFocus={() => onHot(n.id)} aria-label={timed ? t('notes.goTo', { time: fmt.duration(n.at) }) : undefined}>
              {framed ? <Frame note={n} state={f.index?.image?.state} /> : <b className="num">{timed ? fmt.duration(n.at) : i + 1}</b>}
              <span>{timed && n.title && <strong>{n.title}</strong>}{n.text ? <span className="kai">{n.text}</span> : !n.title && <em>{t('notes.onlyMarks')}</em>}</span>
            </button>
            {timed && (
              <span className={s.actions}>
                <IconButton icon="edit" size="sm" tone="art" label={t('notes.edit')} onClick={() => onEdit(n)} />
                <IconButton icon="trash" size="sm" tone="art" label={t('notes.remove')} onClick={() => onRemove(n)} />
              </span>
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}

/** The picture a video shows at the moment of a note, or the place it is going to have. state: of the index of its frames */
function Frame({ note, state }) {
  const t = useT();
  return (
    <span className={s.frame} data-empty={!note.frame} data-state={state} title={note.frame ? undefined : t('notes.noFrame')}>
      {note.frame && <img src={note.frame} alt="" draggable={false} />}
      <MomentFlag at={note.at} className={s.at} />
    </span>
  );
}
