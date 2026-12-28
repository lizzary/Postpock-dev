import { useEffect, useState } from 'react';
import { useLargestFiles } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { Button, Chip } from '../../components/controls.jsx';
import { Picture } from '../../components/media.jsx';
import { kindColour } from './kinds.js';
import { useAmount } from './amounts.js';
import s from './Lists.module.css';

const FIRST = 8, MORE = 16;

/** How the room is shared out among files of different sizes, and the largest ones. scope: { platformId | authorId } */
export function LargestFiles({ scope, kind }) {
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const [size, setSize] = useState(null);
  const [ext, setExt] = useState(null);
  const [limit, setLimit] = useState(FIRST);
  const where = JSON.stringify({ ...scope, kind });
  useEffect(() => { setSize(null); setExt(null); }, [where]);
  useEffect(() => { setLimit(FIRST); }, [where, size, ext]);
  const { data, loading } = useLargestFiles({ ...scope, ...(kind ? { kind } : {}), ...(ext != null ? { ext } : {}), ...(size ? { size } : {}), limit });
  if (!data) return <section className={s.files} />;
  const largest = Math.max(1, ...data.sizes.map((x) => x.bytes)), left = data.total - data.items.length;
  return (
    <section className={s.files}>
      <h3>{t('stats.files.sizes')}</h3>
      <ul className={`${s.sizes} num`} style={kind ? { '--of': kindColour(kind) } : undefined}>
        {data.sizes.map((x, i) => (
          <li key={x.id}>
            <button type="button" aria-pressed={size === x.id} data-off={!!size && size !== x.id} disabled={!x.files && size !== x.id} onClick={() => setSize(size === x.id ? null : x.id)}>
              <span className={s.sizeName}>{sizeName(t, fmt, data.sizes, i)}</span>
              <span className={s.sizeBar} style={{ '--share': x.bytes / largest }} aria-hidden="true">{x.files > 0 && <i />}</span>
              <span className={s.sizeAmount}>{amount('bytes', x.bytes)}</span>
              <span className={s.sizeCount}>{amount('files', x.files)}</span>
            </button>
          </li>
        ))}
      </ul>
      <h3>{t('stats.files.largest')}</h3>
      {/* not those of the kind before, which are here until the next ones have been read */}
      {kind && data.kind === kind && (data.exts.length > 1 || ext != null) && <div className={s.exts}>{data.exts.map((x) => <Chip key={x.ext} selected={ext === x.ext} count={fmt.number(x.files)} onClick={() => setExt(ext === x.ext ? null : x.ext)}>{x.ext || t('stats.files.noExt')}</Chip>)}</div>}
      <ol className={s.fileList}>
        {data.items.map((f) => (
          <li key={f.id}>
            <Link to={paths.post(f.post.id)} className={s.fileLink} {...about(f.cover ? { type: 'post', post: { ...f.post, cover: f.url }, author: f.author } : { type: 'file', file: { ...f, kind: f.mediaKind, preview: f.url }, post: f.post, author: f.author })}>
              {f.url ? <Picture src={f.url} className={s.thumb} /> : <span className={`${s.ext} typed`} style={{ '--tint': kindColour(f.kind) }}>{f.ext}</span>}
              <span className={s.fileText}><span className={s.fileName}>{f.name}{f.ext && '.' + f.ext}</span><span className={s.filePost}>{scope.authorId ? f.post.title : `${f.author.name} · ${f.post.title}`}</span></span>
              <span className={`${s.fileSize} num`}>{fmt.bytes(f.size)}</span>
            </Link>
          </li>
        ))}
      </ol>
      {!data.items.length && <p className={s.noFiles}>{t('stats.nothingOfThat')}</p>}
      {left > 0 && <Button variant="ghost" size="sm" className={s.more} disabled={loading} onClick={() => setLimit((n) => n + MORE)}>{t('stats.showMore', { n: Math.min(MORE, left) })}</Button>}
    </section>
  );
}

/** Only omit the first unit if the two bounds share it. */
function sizeName(t, fmt, sizes, i) {
  const from = sizes[i].from, to = sizes[i - 1]?.from, round = (n) => fmt.bytes(n).replace(/[.,]0(?=\s)/, '');
  if (to == null) return t('stats.files.over', { size: round(from) });
  if (!from) return t('stats.files.under', { size: round(to) });
  const low = round(from), high = round(to);
  return t('stats.files.between', { from: low.split(' ')[1] === high.split(' ')[1] ? low.split(' ')[0] : low, to: high });
}
