import { useMemo, useState } from 'react';
import { usePostFiles, useSpace } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { FILE_ICON } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { byKind, kindColour } from './kinds.js';
import { useAmount } from './amounts.js';
import s from './Lists.module.css';

const FIRST = 10, MORE = 20;
const COLUMNS = ['posts', 'files', 'bytes'];
const byName = new Intl.Collator(undefined, { numeric: true });

/**
 * How the scope is built up: platforms, their authors, their posts, and the files of those. Every level unfolds in
 * place; the names lead to where a part belongs.
 */
export function Outline({ space, measure }) {
  const t = useT();
  const level = space.author ? 'posts' : space.platform ? 'authors' : 'platforms', columns = level === 'posts' ? COLUMNS.slice(1) : COLUMNS;
  const [own, setOwn] = useState(null);                 // a column that was chosen here; otherwise it goes with the map
  const [before, setBefore] = useState(measure);
  if (before !== measure) { setBefore(measure); setOwn(null); }
  const sort = own ?? { by: measure, up: false };
  const order = (by) => setOwn(sort.by === by ? { by, up: !sort.up } : { by, up: by === 'name' });
  const head = (by, label) => (
    <th key={by} scope="col" data-col={by} aria-sort={sort.by === by ? (sort.up ? 'ascending' : 'descending') : undefined}>
      <button type="button" onClick={() => order(by)}>{label}<Icon name={sort.by === by && sort.up ? 'chevron-up' : 'chevron-down'} size={13} /></button>
    </th>
  );
  return (
    <section className={s.outline}>
      <table>
        <caption>{t(`stats.outline.${level}`)}</caption>
        <thead><tr>{head('name', t('stats.outline.name'))}{columns.map((c) => head(c, t(`stats.measures.${c}`)))}</tr></thead>
        <tbody key={`${space.platform?.id}:${space.author?.id}`}>
          <Rows parts={space.parts} depth={0} sort={sort} columns={columns} />
        </tbody>
      </table>
    </section>
  );
}

/** Parts of the same whole, the first few of them; the rest on request. Their bars are compared with each other only. */
function Rows({ parts, depth, sort, columns }) {
  const t = useT();
  // Both the hierarchy and each post's files arrive in descending size order.
  const largest = parts[0]?.bytes || 1;
  const [shown, setShown] = useState(FIRST);
  const sorted = useMemo(() => {
    if (sort.by === 'bytes' && !sort.up) return parts;
    const compare = sort.by === 'name' ? (a, b) => byName.compare(a.name, b.name)
      : (a, b) => a[sort.by] - b[sort.by] || a.bytes - b.bytes;
    return [...parts].sort((a, b) => sort.up ? compare(a, b) : compare(b, a));
  }, [parts, sort.by, sort.up]);
  const left = sorted.length - shown;
  return (
    <>
      {sorted.slice(0, shown).map((part) => <Row key={part.id} part={part} depth={depth} largest={largest} sort={sort} columns={columns} />)}
      {left > 0 && <tr className={s.moreRow}><td colSpan={columns.length + 1} style={{ '--depth': depth }}><button type="button" onClick={() => setShown((n) => n + MORE)}>{t('stats.showMore', { n: Math.min(MORE, left) })}</button></td></tr>}
    </>
  );
}

function Row({ part, depth, largest, sort, columns }) {
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const [open, setOpen] = useState(false);
  const { type } = part, leaf = type === 'file' || (type === 'post' && !part.files) || (type === 'platform' && !part.authors) || (type === 'author' && !part.posts);
  const to = { platform: () => paths.stats({ platformId: part.id }), author: () => paths.stats({ authorId: part.id }), post: () => paths.post(part.id) }[type]?.();
  const look = {
    platform: () => <PlatformMark platform={part} size={22} />, author: () => <Avatar src={part.avatar} name={part.name} size={24} />,
    post: () => <Picture src={part.cover} className={s.cover} />, file: () => <Icon name={FILE_ICON[part.kind]} size={16} className={s.fileIcon} />,
  }[type]();
  const kinds = byKind(part, 'bytes'), inside = { depth: depth + 1, sort, columns };
  return (
    <>
      <tr data-type={type} data-inner={depth > 0}>
        <th scope="row" style={{ '--depth': depth }}>
          <span className={s.part}>
            {leaf ? <span className={s.fold} /> : <button type="button" className={s.fold} aria-expanded={open} aria-label={part.name} onClick={() => setOpen((v) => !v)}><Icon name="chevron-right" size={15} /></button>}
            {look}
            {to ? <Link to={to} className={s.name}>{part.name}</Link> : <span className={s.name}>{part.name}</span>}
            {type === 'platform' && <span className={`${s.also} num`}>{t('home.authors', { n: fmt.number(part.authors) })}</span>}
            {type === 'author' && <DatabaseMark id={part.databaseId} size={13} />}
            {type === 'author' && <Tooltip label={t('stats.toAuthor')}><Link to={paths.author(part.id)} className={s.page} aria-label={`${part.name}: ${t('stats.toAuthor')}`}><Icon name="arrow-up-right" size={15} /></Link></Tooltip>}
          </span>
        </th>
        {columns.map((c) => (
          <td key={c} data-col={c} className="num">
            {c !== 'bytes' ? (type === 'file' || (type === 'post' && c === 'posts') ? '' : fmt.number(part[c])) : (
              <Tooltip label={<Contents kinds={part.kinds} />} placement="top" disabled={type === 'file' || !kinds.length}>
                <span className={s.measure}>
                  <span className={s.bar} style={{ '--share': part.bytes / largest }} aria-hidden="true">{kinds.map((k) => <i key={k.kind} style={{ flexGrow: k.value, background: kindColour(k.kind) }} />)}</span>
                  <span className={s.amount}>{amount('bytes', part.bytes)}</span>
                  {type !== 'file' && <span className="sr-only">{kinds.map((k) => `${t(`stats.kinds.${k.kind}`)}: ${amount('files', part.kinds[k.kind].files)}, ${amount('bytes', k.value)}`).join('; ')}</span>}
                </span>
              </Tooltip>
            )}
          </td>
        ))}
      </tr>
      {open && !leaf && (type === 'author' ? <PostsOf author={part} {...inside} /> : type === 'post' ? <FilesOf id={part.id} {...inside} /> : <Rows parts={part.parts} {...inside} />)}
    </>
  );
}

/** What a part is made up of: how many files of each kind, and what they take up. */
function Contents({ kinds }) {
  const t = useT();
  const amount = useAmount();
  return (
    <span className={`${s.contents} num`}>
      {byKind({ kinds }, 'bytes').map(({ kind, value }) => <span key={kind}><i style={{ background: kindColour(kind) }} />{t(`stats.kinds.${kind}`)}<span>{amount('files', kinds[kind].files)}</span><b>{amount('bytes', value)}</b></span>)}
    </span>
  );
}

/** The posts of an author, which are only read when they are asked for. */
function PostsOf({ author, ...rest }) {
  const { data, error, refetch } = useSpace({ authorId: author.id });
  return <Details parts={data?.parts} retry={error || data === null ? refetch : null} {...rest} />;
}

function FilesOf({ id, ...rest }) {
  const { data, error, refetch } = usePostFiles(id);
  return <Details parts={data} retry={error ? refetch : null} {...rest} />;
}

function Details({ parts, retry, ...rest }) {
  const t = useT();
  if (parts) return <Rows parts={parts} {...rest} />;
  return <tr className={s.moreRow}><td colSpan={rest.columns.length + 1} className={s.waiting} style={{ '--depth': rest.depth }}>
    {retry ? <button type="button" onClick={retry}>{t('common.retry')}</button> : <Spinner size={16} />}
  </td></tr>;
}
