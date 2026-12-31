import { useImperativeHandle, useLayoutEffect, useRef } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { FILE_ICON } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { isField } from '../../lib/keyboard.js';
import { calm } from '../../lib/motion.js';
import { Icon } from '../../icons/Icon.jsx';
import { Skeleton } from '../../components/feedback.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { MomentFlag } from '../../components/moment.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { waveOf } from '../../components/wave.js';
import { isOver } from './SearchProgress.jsx';
import s from './SearchResults.module.css';

const NOTES = 3;                 // of a post that are shown; how many more there are is said after them
/** The notes of a post that are among the results, each a way to its own place in it. */
export const notesOf = (hit) => (hit.notes ?? []).slice(0, NOTES);

/** A text in which something was found. ranges: [[from, to]] */
export function Marked({ text, ranges }) {
  if (!ranges?.length) return text;
  const out = [];
  let at = 0;
  ranges.forEach(([a, b], i) => { out.push(text.slice(at, a), <mark key={i}>{text.slice(a, b)}</mark>); at = b; });
  out.push(text.slice(at));
  return out;
}

/** What lies on the picture of a video: that it is one, and the moment that was found. */
function Marks({ moment }) {
  return <span className={s.marks}><span className={s.play}><Icon name="play" size={11} /></span>{moment && <MomentFlag at={moment.at} />}</span>;
}

/** A note that was found, with what it is about: the picture, the frame of the video, or the sound. row: see SearchResults */
function NoteHit({ note: { fileId, kind, url, moment, snippet }, row }) {
  const t = useT();
  const fmt = useFormat();
  const { text, ranges } = snippet;
  return (
    <button type="button" className={s.note} {...row} aria-label={moment ? t('search.noteAt', { time: fmt.duration(moment.at), text }) : t('search.noteOn', { text })}>
      {kind === 'audio' ? <span className={s.still} data-kind="audio"><span className={s.wave} aria-hidden="true">{waveOf(fileId, 16).map((h, i) => <i key={i} style={{ height: `${h * 100}%` }} />)}</span>{moment && <MomentFlag at={moment.at} className={s.flag} />}</span>
        : <Picture src={moment?.frame ?? url} className={s.still}>{kind === 'video' && moment && <MomentFlag at={moment.at} className={s.flag} />}</Picture>}
      <span className={`${s.said} kai clamp-2`}><Marked text={text} ranges={ranges} /></span>
    </button>
  );
}

/**
 * What was found so far. Where a way to search is still going to put something there is a place for it already, so that
 * nothing moves when it comes.
 * question: what the results are for (null: none yet), words: its words · pictures: { picture, scenes }: those that are shown of what each of these ways has found, onAll(way): show the rest
 * active: the key of the result that Enter opens, onPoint(key), onChoose(key) · onLeave(): another page is opened from here · ref: { goTo(way), reveal(key) }
 */
export function SearchResults({ ref, found, question, words, pictures, active, onPoint, onChoose, onAll, onLeave, children }) {
  const t = useT();
  const fmt = useFormat();
  const box = useRef(null);
  const { ways, done, platforms, authors, posts } = found;
  const coming = (id) => ways.some((w) => w.id === id && !isOver(w));
  const exact = posts.filter((h) => !h.similar), similar = posts.filter((h) => h.similar);
  useImperativeHandle(ref, () => ({
    goTo: (way) => box.current.querySelector(`[data-way="${way}"]`)?.scrollIntoView({ block: 'start', behavior: calm() ? 'auto' : 'smooth' }),
    reveal: (key) => box.current.querySelector(`[data-key="${CSS.escape(key)}"]`)?.scrollIntoView({ block: 'nearest' }),
  }), []);
  useLayoutEffect(() => { box.current.scrollTop = 0; }, [question]);
  const count = (n) => <span className={`${s.count} num`}>{t('search.results', { n: fmt.number(n) })}</span>;
  const row = (key) => ({ 'data-key': key, 'data-active': key === active, onPointerEnter: () => onPoint(key), onClick: () => onChoose(key) });

  const hit = (h, i) => (
    <li key={h.post.id} className={h.similar ? s.arriving : undefined} style={h.similar ? { '--i': Math.min(i, 10) } : undefined}>
      <button type="button" className={s.hit} {...row(`post:${h.post.id}`)} {...about({ type: 'post', post: { ...h.post, cover: h.post.cover?.url ?? null }, author: h.author, leave: onLeave })}>
        <Picture src={h.post.cover?.url} className={s.hitCover} />
        <span className={s.hitBody}>
          <span className={s.hitTitle}><Marked text={h.post.title} ranges={h.titleRanges} /></span>
          {h.snippet && <span className={s.snippet}><Marked text={h.snippet.text} ranges={h.snippet.ranges} /></span>}
          {h.image && <span className={s.fileHit}><Icon name="image" size={13} /><span>{h.image}</span></span>}
          {h.files?.slice(0, 2).map((f) => (
            <span key={f.id} className={s.fileHit}>
              <Icon name={FILE_ICON[f.kind] ?? 'file'} size={13} /><b><Marked text={f.name} ranges={f.ranges} /></b>
              {f.snippet && <span><Marked text={f.snippet.text} ranges={f.snippet.ranges} /></span>}
            </span>
          ))}
          <span className={s.hitMeta}>
            <Avatar src={h.author.avatar} name={h.author.name} size={16} />{h.author.name}<DatabaseMark id={h.author.databaseId} size={12} />
            <span className={s.dot}>·</span>{fmt.dateSmart(h.post.publishedAt)}
            {h.matched.map((m) => <span key={m} className={s.badge}>{t(`search.matched.${m}`)}</span>)}
          </span>
        </span>
        <Icon name="arrow-right" size={16} className={s.go} />
      </button>
      {h.notes?.length > 0 && (
        <div className={s.notes}>
          {notesOf(h).map((n, k) => <NoteHit key={k} note={n} row={row(`note:${h.post.id}:${k}`)} />)}
          {h.notes.length > NOTES && <span className={`${s.moreNotes} num`}>{t('search.moreNotes', { n: fmt.number(h.notes.length - NOTES) })}</span>}
        </div>
      )}
    </li>
  );
  /** What the menu of a picture is about: a cover stands for its post. */
  const pictureOf = (x) => {
    const dot = x.name.lastIndexOf('.');
    return x.cover ? { type: 'post', post: { ...x.post, cover: x.url }, author: x.author, leave: onLeave }
      : { type: 'file', view: x.kind === 'video' ? () => onChoose(`${x.way}:${x.id}`) : undefined, file: { id: x.id, kind: x.kind, name: dot > 0 ? x.name.slice(0, dot) : x.name, ext: dot > 0 ? x.name.slice(dot + 1) : '', url: x.url, preview: x.moment?.frame ?? x.url }, post: x.post, author: x.author, leave: onLeave };
  };
  const gallery = (way, title, all, places) => (pictures[way].length > 0 || coming(way)) && (
    <section data-way={way}>
      <h4 className={s.section}>
        {title}
        {pictures[way].length < all.length && <button type="button" className={s.showAll} onClick={() => onAll(way)}>{t('search.allImages', { n: all.length })}</button>}
      </h4>
      <div className={s.images}>
        {pictures[way].map((x, i) => (
          <button key={x.id} type="button" className={s.imageHit} style={{ '--i': Math.min(i, 14) }} {...row(`${way}:${x.id}`)} {...about(pictureOf({ ...x, way }))} aria-label={x.moment ? t('search.frameAt', { title: x.post.title, time: fmt.duration(x.moment.at) }) : undefined}>
            <Picture src={x.moment?.frame ?? x.url} alt={x.name} className={s.imagePic}>{x.kind === 'video' && <Marks moment={x.moment} />}</Picture>
            <span className={s.imageTitle}>{x.post.title}</span>
            <span className={s.imageAuthor}><Avatar src={x.author.avatar} name={x.author.name} size={14} />{x.author.name}<DatabaseMark id={x.author.databaseId} size={12} /></span>
          </button>
        ))}
        {!pictures[way].length && Array.from({ length: places }, (_, i) => <span key={i} className={s.imageWait} aria-hidden="true"><Skeleton className={s.imagePic} /><Skeleton className={s.line} /></span>)}
      </div>
    </section>
  );
  const more = similar.length > 0 || pictures.scenes.length > 0 || coming('meaning') || coming('scenes');
  const wordless = !!words && !coming('words') && !platforms.length && !authors.length && !exact.length && more;
  // a finger on the results: the keyboard makes room for them
  const putAwayKeyboard = () => { if (isField(document.activeElement)) document.activeElement.blur(); };
  return (
    <div ref={box} className={s.results} aria-busy={!done} onTouchMove={putAwayKeyboard}>
      {gallery('picture', t('search.resultsImages'), found.images, 8)}
      {question && gallery('scenes', t('search.resultsScenes'), found.scenes, 4)}
      {platforms.length > 0 && (
        <section data-way="words">
          <h4 className={s.section}>{t('picker.platforms')}</h4>
          <div className={s.authors}>
            {platforms.map((p) => (
              <button key={p.id} type="button" className={s.authorHit} {...row(`platform:${p.id}`)} {...about({ type: 'platform', platform: p, open: () => onChoose(`platform:${p.id}`) })}>
                <PlatformMark platform={p} size={28} /><span className={s.authorName}>{p.name}</span>
              </button>
            ))}
          </div>
        </section>
      )}
      {authors.length > 0 && (
        <section data-way="words">
          <h4 className={s.section}>{t('search.resultsAuthors')}</h4>
          <div className={s.authors}>
            {authors.map((a) => (
              <button key={a.id} type="button" className={s.authorHit} {...row(`author:${a.id}`)} {...about({ type: 'author', author: a, leave: onLeave })}>
                <Avatar src={a.avatar} name={a.name} size={34} />
                <span className={s.authorName}><Marked text={a.name} ranges={a.nameRanges} /></span><DatabaseMark id={a.databaseId} />
                {a.postCount != null && <span className={s.authorMeta}>{t('home.posts', { n: a.postCount })}</span>}
              </button>
            ))}
          </div>
        </section>
      )}
      {exact.length > 0 && (
        <section data-way="words">
          <h4 className={s.section}>{t('search.resultsPosts')}{count(found.total)}</h4>
          <ul>{exact.map(hit)}</ul>
        </section>
      )}
      {wordless && <p className={s.wordless}>{t('search.noneWords')}</p>}
      {(similar.length > 0 || (coming('meaning') && question)) && (
        <section data-way="meaning">
          <h4 className={s.section}>{t('search.resultsSimilar')}{similar.length > 0 && count(found.similar)}</h4>
          <ul>{similar.map(hit)}</ul>
          {!similar.length && [0, 1].map((i) => <div key={i} className={s.wait} aria-hidden="true"><Skeleton className={s.hitCover} /><span><Skeleton className={s.line} /><Skeleton className={s.line} /></span></div>)}
        </section>
      )}
      {children}
    </div>
  );
}
