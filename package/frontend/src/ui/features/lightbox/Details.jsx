import { useLayoutEffect, useRef, useState } from 'react';
import { mediaActions, useDatabaseOf, useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { usePull } from '../../lib/usePull.js';
import { IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { useEscape } from '../../components/overlay.jsx';
import s from './Details.module.css';

/** Everything that is known about a file, and its notes; on a phone it comes up from below, under the picture. onHot(id): a note is pointed at · onNote, onEdit, onRemove: with the note · onLeave: another window is opened from here */
export function Details({ open, item, onHot, onClose, onLeave, onNote, onEdit, onRemove }) {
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
      {f && <Notes f={f} onLeave={onLeave} onHot={onHot} onNote={onNote} onEdit={onEdit} onRemove={onRemove} />}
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
    ['library', database && <DatabaseTag id={database.id} />],
    ['post', <Link to={paths.post(f.post.id)} className={s.link}>{f.post.title}</Link>],
    ['name', <span className={s.name}>{f.name}.{f.ext}</span>],
    ['resolution', f.width && f.height ? `${f.width} × ${f.height}` : null],
    ['duration', f.duration ? fmt.duration(f.duration) : null],
    ['size', fmt.bytes(f.size)],
    ['saved', fmt.dateTime(f.savedAt)],
    ['index', f.index && <IndexState state={f.index} kind="image" id={f.id} onLeave={onLeave} />],
  ];
  return <dl className={`${s.facts} num`}>{facts.map(([k, value]) => value && <div key={k}><dt>{t(`lightbox.facts.${k}`)}</dt><dd>{value}</dd></div>)}</dl>;
}

/** How something stands in the index of its kind ('image' | 'text'), and the way to have it done. id: what is indexed then, a file or a post */
function IndexState({ state, kind, id, onLeave, className = '', title }) {
  const t = useT();
  const { ready } = useIndexing();
  const { open } = useOverlays();
  const [busy, setBusy] = useState(false);
  const works = ready[kind], todo = ['none', 'stale', 'failed'].includes(state);
  const start = async () => {
    setBusy(true);
    const result = await mediaActions.submitIndex(kind === 'text' ? { postId: id } : { fileIds: [id] }).catch(() => null);
    setBusy(false);
    if (!result) return;
    const { accepted } = result;
    toast(accepted ? t('indexing.started', { n: accepted }) : t('indexing.nothingToDo'), accepted ? { tone: 'ok', icon: 'index' } : { tone: 'warn' });
  };
  return (
    <span className={`${s.index} ${className}`} data-state={state} title={title}>
      <i />{t(`indexing.states.${state}`)}
      {todo && (works ? <button type="button" disabled={busy} onClick={start}>{t('multimedia.indexFiles')}</button> : <button type="button" onClick={() => { onLeave(); open('index', { part: 'models' }); }}>{t('indexing.chooseModel')}</button>)}
    </span>
  );
}

function Notes({ f, onLeave, onHot, onNote, onEdit, onRemove }) {
  const t = useT();
  const fmt = useFormat();
  const timed = f.kind !== 'image';
  return (
    <section className={s.notes} data-still={!timed}>
      <header>
        <h3>{t('notes.title')}{f.notes.length > 0 && <span className="num">{f.notes.length}</span>}</h3>
        {f.notesIndex && <IndexState state={f.notesIndex} kind="text" id={f.post.id} onLeave={onLeave} className={s.notesIndex} title={t('notes.inText')} />}
      </header>
      {!f.notes.length && <p className={s.none}>{t('notes.none')}</p>}
      <ol onPointerLeave={() => onHot(null)}>
        {f.notes.map((n, i) => (
          <li key={n.id} className={s.note} onPointerEnter={() => onHot(n.id)}>
            <button type="button" className={s.go} onClick={() => onNote(n)} onFocus={() => onHot(n.id)} aria-label={timed ? t('notes.goTo', { time: fmt.duration(n.at) }) : undefined}>
              <b className="num">{timed ? fmt.duration(n.at) : i + 1}</b>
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
