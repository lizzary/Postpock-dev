import { useMemo } from 'react';
import { useIndexFiles } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText, indexError } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { FILE_ICON, tintOf } from '../../lib/files.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Tick } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import { indexesOf } from './parts.js';
import s from './FilesTray.module.css';

/**
 * The files of a post as a contact sheet: pictures and videos as pictures, the rest by type, each with its status, or two
 * where that of its notes is another one. Those that can be indexed are chosen or left out one by one; the others are only
 * there so that nothing seems to be missing.
 */
export function FilesTray({ post, picked, onPick }) {
  const t = useT();
  const fmt = useFormat();
  const { data: files, settled, error, refetch } = useIndexFiles(post.id);
  const statuses = useMemo(() => new Map(post.files.map((f) => [f.id, f])), [post.files]);          // these keep up while files are indexed
  if (!settled) return <div className={s.none} role="status">
    {error ? <>{errorText(t, error)} <Button size="sm" onClick={refetch}>{t('common.retry')}</Button></>
      : <><Spinner />{t('common.loading')}</>}
  </div>;
  if (!files.length) return <p className={s.none}>{t('indexing.noFiles')}</p>;
  return (
    <div className={s.tray}>
      {files.map((f) => {
        const on = picked.has(f.id), now = statuses.get(f.id) ?? f, kinds = indexesOf(now), able = kinds.length > 0;
        const lines = kinds.every((k) => now[k] === now[kinds[0]] && now[k] !== 'failed') ? kinds.slice(0, 1) : kinds;
        const says = (kind) => (now[kind] === 'failed' && f.errors[kind] ? indexError(t, f.errors[kind]) : t(`indexing.states.${now[kind]}`));
        const body = (
          <>
            <span className={s.pic}>
              {f.url ? <Picture src={f.url} className={s.img} /> : f.ext && <span className={`${s.type} typed`} style={{ '--tint': tintOf(f.ext) }}><Icon name={FILE_ICON[f.type] ?? 'file'} size={20} /><b>{f.ext}</b></span>}
              {able && <span className={s.tick}><Tick state={on ? 'on' : 'off'} size={16} /></span>}
              {(f.kind === 'video' || f.notes > 0) && (
                <span className={`${s.marks} num`}>
                  {f.kind === 'video' && <span><Icon name="play" size={11} /></span>}
                  {f.notes > 0 && <span title={t('indexing.hasNotes', { n: f.notes })}><Icon name="note" size={12} />{f.notes}</span>}
                </span>
              )}
            </span>
            <span className={s.name}>{f.name}</span>
            {lines.map((kind) => <span key={kind} className={s.state} data-state={now[kind]}><i />{lines.length > 1 && <b>{t(`indexing.kinds.${kind === 'image' && f.kind === 'video' ? 'video' : kind}`)}</b>}{says(kind)}</span>)}
            {!able && <span className={s.state} data-state="off"><i />{t(f.kind === 'video' ? 'indexing.needs.image' : f.kind === 'audio' ? 'indexing.needsNotes' : 'indexing.unsupported')}</span>}
          </>
        );
        const title = f.size ? `${f.name} · ${fmt.bytes(f.size)}` : undefined;
        return able
          ? <button key={f.id} type="button" role="checkbox" aria-checked={on} className={s.tile} title={title} onClick={() => onPick([f.id], !on)}>{body}</button>
          : <div key={f.id} className={s.tile} data-off="" title={title}>{body}</div>;
      })}
    </div>
  );
}
