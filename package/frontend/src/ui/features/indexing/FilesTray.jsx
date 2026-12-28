import { useMemo } from 'react';
import { useIndexFiles } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { FILE_ICON, tintOf } from '../../lib/files.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Tick } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import s from './FilesTray.module.css';

/**
 * The files of a post as a contact sheet: pictures as pictures, the rest by type, each with its status. Those that can
 * be indexed are chosen or left out one by one; the others are only there so that nothing seems to be missing.
 */
export function FilesTray({ post, picked, onPick }) {
  const t = useT();
  const fmt = useFormat();
  const { data: files, settled, error, refetch } = useIndexFiles(post.id);
  const statuses = useMemo(() => new Map(post.files.map((f) => [f.id, f.status])), [post.files]);
  if (!settled) return <div className={s.none} role="status">
    {error ? <>{errorText(t, error)} <Button size="sm" onClick={refetch}>{t('common.retry')}</Button></>
      : <><Spinner />{t('common.loading')}</>}
  </div>;
  if (!files.length) return <p className={s.none}>{t('indexing.noFiles')}</p>;
  return (
    <div className={s.tray}>
      {files.map((f) => {
        const on = picked.has(f.id), status = f.kind && (statuses.get(f.id) ?? f.status);
        const reason = `indexing.errors.${f.error}`;
        const says = !f.kind ? t('indexing.unsupported') : status === 'failed' && f.error
          ? (t(reason) === reason ? errorText(t, { code: f.error }) : t(reason))
          : t(`indexing.states.${status}`);
        const body = (
          <>
            <span className={s.pic}>
              {f.url ? <Picture src={f.url} className={s.img} /> : f.ext && <span className={`${s.type} typed`} style={{ '--tint': tintOf(f.ext) }}><Icon name={FILE_ICON[f.type] ?? 'file'} size={20} /><b>{f.ext}</b></span>}
              {f.kind && <span className={s.tick}><Tick state={on ? 'on' : 'off'} size={16} /></span>}
            </span>
            <span className={s.name}>{f.name}</span>
            <span className={s.state} data-state={status ?? 'off'}><i />{says}</span>
          </>
        );
        const title = f.size ? `${f.name} · ${fmt.bytes(f.size)}` : undefined;
        return f.kind
          ? <button key={f.id} type="button" role="checkbox" aria-checked={on} className={s.tile} title={title} onClick={() => onPick([f.id], !on)}>{body}</button>
          : <div key={f.id} className={s.tile} data-off="" title={title}>{body}</div>;
      })}
    </div>
  );
}
