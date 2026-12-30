import { useMemo } from 'react';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton, Tick } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { Wall } from './Wall.jsx';
import s from './Section.module.css';

const tickState = (n, of) => (!n ? 'off' : n === of ? 'on' : 'mixed');

/**
 * One stretch of the multimedia page: the wall of an author, a month, or simply what was found. A long wall is folded to its
 * first rows; the next one looks out from under them and pulls the rest along.
 * section: see layPage · heading: null for none; { platform: named above it, where another one begins, wide: with the way to only this author }
 */
export function Section({ section, found, get, width, columns, view, heading, byline, picked, selecting, on, onUnfold, onFold }) {
  const t = useT();
  const fmt = useFormat();
  const { group, from, to, folded, left } = section, author = group?.author;
  const whole = useMemo(() => (group ? found.ids.slice(group.start, group.start + group.count) : []), [found, group]);
  const chosen = selecting && group ? whole.reduce((n, id) => n + picked.has(id), 0) : 0;
  return (
    <section className={s.section} aria-label={author?.name}>
      {heading?.platform && <h2 className={s.platform}><PlatformMark platform={heading.platform} size={24} />{heading.platform.name}</h2>}
      {heading && (
        <header className={s.head} data-month={!!group.month}>
          {selecting && <button type="button" role="checkbox" aria-checked={chosen === group.count ? true : chosen ? 'mixed' : false} aria-label={t('multimedia.selectAuthor')} className={s.tick} onClick={() => on.setMany(whole, chosen !== group.count)}><Tick state={tickState(chosen, group.count)} size={17} /></button>}
          {author ? <Link to={paths.author(author.id)} className={s.author}><Avatar src={author.avatar} name={author.name} size={28} /><DatabaseMark id={author.databaseId} /><span>{author.name}</span></Link> : <h2 className={s.month}>{fmt.month(new Date(`${group.month}-01T12:00`))}</h2>}
          <span className={`${s.meta} num`}>{author && `${t('multimedia.posts', { n: fmt.number(group.posts) })} · `}{t('multimedia.files', { n: fmt.number(group.count) })}</span>
          {heading.wide && <IconButton icon="filter" size="sm" label={t('multimedia.only')} className={s.only} onClick={on.only(author.id)} />}
          {left != null && <button type="button" className={s.fold} aria-expanded={!folded} onClick={folded ? onUnfold : onFold}>{t(folded ? 'multimedia.unfold' : 'multimedia.fold', { n: fmt.number(left) })}<Icon name={folded ? 'chevron-down' : 'chevron-up'} size={14} /></button>}
        </header>
      )}
      <div className={s.hung}>
        <Wall found={found} from={from} to={to} get={get} width={width} columns={columns} view={view} folded={folded} byline={byline} picked={picked} selecting={selecting} on={on} />
        {folded && <button type="button" className={s.peek} tabIndex={-1} aria-hidden="true" onClick={onUnfold}><span>{t('multimedia.unfold', { n: fmt.number(left) })}<Icon name="chevron-down" size={15} /></span></button>}
      </div>
      {!folded && left > 0 && <button type="button" className={s.more} onClick={onUnfold}>{t('multimedia.unfold', { n: fmt.number(left) })}<Icon name="chevron-down" size={15} /></button>}
    </section>
  );
}
