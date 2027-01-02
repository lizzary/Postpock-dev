import { memo, useMemo } from 'react';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { heightFor } from '../../lib/useNear.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton, Tick } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Skeleton } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { Wall } from './Wall.jsx';
import s from './Section.module.css';

const tickState = (n, of) => (!n ? 'off' : n === of ? 'on' : 'mixed');
/** What each way to search has found has a name of its own, and the sign of the way. */
const WAYS = { picture: ['image-search', 'search.resultsImages'], scenes: ['image', 'search.resultsScenes'], words: ['text', 'search.resultsWords'], meaning: ['fuzzy', 'search.resultsSimilar'] };

/** How much hangs on a wall. The rest of what belongs together can be on other pages: then which part of it this is. */
function amountOf(t, n, { group: { start, count, posts, author }, from, to, rows }) {
  if (rows) return t('search.states.running');
  if (from > start || to < start + count) return t('multimedia.part', { from: n(from - start + 1), to: n(to - start), total: n(count) });
  return `${author ? `${t('multimedia.posts', { n: n(posts) })} · ` : ''}${t('multimedia.files', { n: n(count) })}`;
}

/**
 * A wall with its heading, which stays in view for as long as the wall does: an author, a month, or what one way to search has found.
 * wall: see layWalls · range: see Wall · platforms: named beside their authors, null where that goes without saying · on.only(authorId): show
 * nothing but this author, on.unfold(way): show all that was found that way
 */
export const Section = memo(function Section({ wall, range, found, get, view, byline, platforms, picked, selecting, on }) {
  const t = useT();
  const fmt = useFormat();
  const { group, left, head, rows } = wall, author = group?.author, [sign, called] = WAYS[group?.way] ?? [];
  const whole = useMemo(() => (group?.count ? found.ids.slice(group.start, group.start + group.count) : []), [found, group]);
  const chosen = selecting ? whole.reduce((n, id) => n + picked.has(id), 0) : 0;
  const platform = author && platforms?.find((p) => p.id === author.platformId);
  return (
    <section className={s.section} style={{ top: wall.y, height: heightFor(wall.height) }} data-way={group?.way} aria-label={author?.name ?? (called && t(called))}>
      {head > 0 && (
        <header className={s.head} style={{ height: head }}>
          {selecting && !rows && <button type="button" role="checkbox" aria-checked={chosen === group.count ? true : chosen ? 'mixed' : false} aria-label={t(author ? 'multimedia.selectAuthor' : 'multimedia.selectThese')} className={s.tick} onClick={() => on.setMany(whole, chosen !== group.count)}><Tick state={tickState(chosen, group.count)} size={17} /></button>}
          {author ? <Link to={paths.author(author.id)} className={s.author}><Avatar src={author.avatar} name={author.name} size={28} /><DatabaseMark id={author.databaseId} /><span>{author.name}</span></Link>
            : <h2 className={s.title}>{sign && <Icon name={sign} size={17} />}{called ? t(called) : fmt.month(new Date(`${group.month}-01T12:00`))}</h2>}
          {platform && <span className={s.platform}><PlatformMark platform={platform} size={16} />{platform.name}</span>}
          {!left && <span className={`${s.meta} num`}>{amountOf(t, fmt.number, wall)}</span>}
          {platforms && author && <IconButton icon="filter" size="sm" label={t('multimedia.only')} className={s.only} onClick={() => on.only(author.id)} />}
          {left > 0 && <button type="button" className={s.unfold} onClick={() => on.unfold(group.way)}>{t('search.allImages', { n: fmt.number(group.count) })}<Icon name="chevron-down" size={14} /></button>}
        </header>
      )}
      {rows ? <div className={s.places} aria-hidden="true">{wall.laid.tiles.map(({ x, y, w, h }, i) => <Skeleton key={i} style={{ left: x, top: y, width: w, height: h }} />)}</div>
        : <Wall wall={wall} range={range} found={found} get={get} view={view} byline={byline} picked={picked} selecting={selecting} on={on} />}
    </section>
  );
});
