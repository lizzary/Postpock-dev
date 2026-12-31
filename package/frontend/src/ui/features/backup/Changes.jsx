import { useState } from 'react';
import { Link, paths } from '../../../app/router.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Segmented } from '../../components/controls.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { CopyButton } from '../../components/share.jsx';
import s from './BackupSheet.module.css';

const GLYPH = { added: 'plus', modified: 'edit', deleted: 'minus' };

/** What changed, shown as the database's own things (with covers), or as files of the database folder. error: why that is not known */
export function Changes({ data, directory, loading, error, onRetry, baseName, onNavigate }) {
  const t = useT();
  const fmt = useFormat();
  const [view, setView] = useState('items');
  if (!data && error) {
    return (
      <div className={s.same} role="alert" data-problem="">
        <Icon name="alert" size={22} />
        <span>{errorText(t, error)}</span>
        <div className={s.sameActions}>
          <Button size="sm" icon="refresh" onClick={onRetry}>{t('backup.unread.again')}</Button>
          {error.explanation && <CopyButton text={error.explanation} label={t('backup.unread.copy')} />}
        </div>
      </div>
    );
  }
  if (!data) return <div className={s.changesWait}>{loading && <Spinner size={18} />}</div>;
  const none = !data.groups.length;

  return (
    <div className={s.changes}>
      <div className={s.changesHead}>
        <Segmented size="sm" value={view} onChange={setView} label={t('backup.view.items')}
          options={[{ value: 'items', label: t('backup.view.items'), icon: 'image' }, { value: 'files', label: t('backup.view.files'), icon: 'folder' }]} />
        {!none && (
          <span className={`${s.tally} num`}>
            {['added', 'modified', 'deleted'].map((c) => data.summary[c] > 0 && (
              <span key={c} data-change={c}><i />{t(`backup.summary.${c}`, { n: fmt.number(data.summary[c]) })}</span>
            ))}
          </span>
        )}
      </div>
      {none ? (
        <div className={s.same}>
          <Icon name="check-circle" size={22} />
          <span>{baseName ? t('backup.identical', { name: baseName }) : t('backup.emptyFolder')}</span>
        </div>
      ) : view === 'items' ? (
        <div className={s.groups}>
          {data.groups.map((g) => <Group key={`${g.kind}-${g.change}`} g={g} directory={directory} onNavigate={onNavigate} />)}
        </div>
      ) : (
        <FileList files={data.files} />
      )}
    </div>
  );
}

function Group({ g, directory, onNavigate }) {
  const t = useT();
  const fmt = useFormat();
  const more = g.count - g.items.length;
  const author = (id) => directory.authors.find((a) => a.id === id);
  return (
    <section className={s.group} data-change={g.change}>
      <h4 className={s.groupHead}>
        <span className={s.badge} data-change={g.change}><Icon name={GLYPH[g.change]} size={11} stroke={2.2} /></span>
        {t(`backup.groups.${g.kind}.${g.change}`)}
        {g.kind !== 'library' && <span className={`${s.groupCount} num`}>{fmt.number(g.count)}</span>}
      </h4>
      {g.kind === 'post' && (
        <div className={s.covers}>
          {g.items.map((p, i) => {
            const writer = author(p.authorId);
            const name = p.authorName ?? writer?.name;
            const body = (
              <>
                <Picture src={p.cover} className={s.cover} />
                <span className={s.coverText}>
                  <span className={s.coverTitle}>{p.name}</span>
                  {name && <span className={s.coverAuthor}><Avatar src={writer?.avatar} name={name} size={14} />{name}</span>}
                </span>
              </>
            );
            return p.inLibrary
              ? <Link key={p.id} to={paths.post(p.id)} className={s.post} style={{ '--i': i }} onClick={onNavigate}>{body}</Link>
              : <span key={p.id} className={s.post} style={{ '--i': i }} data-gone="true">{body}</span>;
          })}
          {more > 0 && <span className={`${s.more} num`}>{t('backup.moreItems', { n: fmt.number(more) })}</span>}
        </div>
      )}
      {g.kind === 'author' && (
        <div className={s.people}>
          {g.items.map((a) => <span key={a.id} className={s.person}><Avatar src={author(a.id)?.avatar} name={a.name} size={22} />{a.name}</span>)}
          {more > 0 && <span className={`${s.more} num`}>{t('backup.moreItems', { n: fmt.number(more) })}</span>}
        </div>
      )}
      {g.kind === 'platform' && (
        <div className={s.people}>
          {g.items.map((p) => <span key={p.id} className={s.person}><PlatformMark platform={directory.platforms.find((x) => x.id === p.id)} size={20} />{p.name}</span>)}
        </div>
      )}
    </section>
  );
}

function FileList({ files }) {
  const t = useT();
  const fmt = useFormat();
  return (
    <div className={s.files}>
      <ul>
        {files.items.map((f, i) => (
          <li key={f.id} className={s.file} data-change={f.change} style={{ '--k': Math.min(i, 30) }}>
            <span className={s.badge} data-change={f.change}><Icon name={GLYPH[f.change]} size={11} stroke={2.2} /></span>
            <span className={s.filePath}>{f.name}</span>
          </li>
        ))}
      </ul>
      {!files.total && <div className={s.moreFiles}>{t('backup.noFiles')}</div>}
      {files.total > files.items.length && <div className={`${s.moreFiles} num`}>{t('backup.moreFiles', { n: fmt.number(files.total - files.items.length) })}</div>}
    </div>
  );
}
