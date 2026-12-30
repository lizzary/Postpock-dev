import { memo, useEffect, useMemo, useRef, useState } from 'react';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Tick } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PostStrip } from '../../components/PostStrip.jsx';
import { FilesTray } from './FilesTray.jsx';
import { idsOf, tickState } from './parts.js';
import s from './PostsPane.module.css';

/**
 * Something in the list that is only there while its place is near the visible part; otherwise `height` keeps the place.
 * However many posts there are, the page holds no more than what can be seen, with all authors open too.
 * children: a function · now: do not wait for the first look at where it is · onLeave(height it had)
 */
function Near({ list, height, now = false, onLeave, children }) {
  const box = useRef(null);
  const [near, setNear] = useState(now);
  const leave = useRef(onLeave);
  leave.current = onLeave;
  useEffect(() => {
    let was = now;
    const io = new IntersectionObserver((seen) => {
      const { isIntersecting, boundingClientRect } = seen.at(-1);
      if (was && !isIntersecting) leave.current?.(boundingClientRect.height);
      was = isIntersecting;
      setNear(isIntersecting);
    }, { root: list.current, rootMargin: '500px 0px' });
    io.observe(box.current);
    return () => io.disconnect();
  }, [list, now]);
  return <div ref={box} style={near ? undefined : { height }}>{near && children()}</div>;
}
const HEAD = 52, ROW = 46, PAD = 14;          // px, as in the style sheet

/**
 * One author in the list of posts: a line that sums them up, and their posts under it when it is open.
 * shown: the posts that are listed · picked: the ids chosen of them and their files · row: see useRowPicking
 */
export const AuthorGroup = memo(function AuthorGroup({ author, shown, picked, open, startPost, list, onToggle, setPosts, setParts, row }) {
  const [spread, setSpread] = useState(() => new Set(startPost ? [startPost] : []));     // posts whose files are shown
  const [files, setFiles] = useState(0);                                                 // …and the room those take up
  const rows = shown.length * ROW + PAD, height = HEAD + (open ? rows + files : 0);
  return (
    <section className={s.group} data-open={open}>
      <Near list={list} height={height} now={!!startPost} onLeave={(had) => { if (open) setFiles(Math.max(0, had - HEAD - rows)); }}>
        {() => (
          <>
            <AuthorHead author={author} shown={shown} picked={picked} open={open} onToggle={onToggle} setPosts={setPosts} />
            {open && (
              <Near list={list} height={rows + files} now={!!startPost}>
                {() => <Posts author={author} shown={shown} picked={picked} spread={spread} setSpread={setSpread} setParts={setParts} row={row} />}
              </Near>
            )}
          </>
        )}
      </Near>
    </section>
  );
});

function AuthorHead({ author, shown, picked, open, onToggle, setPosts }) {
  const t = useT();
  const fmt = useFormat();
  const items = useMemo(() => author.posts.map((p) => ({ key: p.id, title: p.title, publishedAt: p.publishedAt, status: p.state })), [author]);
  const parts = shown.flatMap(idsOf), n = picked.size ? parts.filter((id) => picked.has(id)).length : 0;
  const count = (state) => author.posts.reduce((sum, p) => sum + (p.state === state), 0);
  const none = count('none'), failed = count('failed');
  return (
    <header className={s.groupHead} onClick={() => onToggle(author.id)}>
      <button type="button" className={s.fold} aria-expanded={open} aria-label={author.name} onClick={(e) => { e.stopPropagation(); onToggle(author.id); }}><Icon name="chevron-right" size={14} /></button>
      <button type="button" className={s.tick} onClick={(e) => { e.stopPropagation(); setPosts(shown.map((p) => p.id), n !== parts.length); }} aria-label={t('common.selectAll')}>
        <Tick state={tickState(n, parts.length)} size={16} />
      </button>
      <Avatar src={author.avatar} name={author.name} size={26} />
      <div className={s.who}>
        <span className={s.whoName}>{author.name}<DatabaseMark id={author.databaseId} size={12} className={s.inDatabase} /></span>
        <span className={`${s.whoMeta} num`}>{author.platform} · {t('home.posts', { n: fmt.number(author.posts.length) })}</span>
      </div>
      <span className={`${s.badges} num`}>
        {none > 0 && <span className={s.badge}>{t('indexing.nNone', { n: none })}</span>}
        {failed > 0 && <span className={s.badge} data-tone="danger">{t('indexing.nFailed', { n: failed })}</span>}
      </span>
      <PostStrip items={items} isOn={(id) => picked.has(id)} onRange={setPosts} label={(p) => t(`indexing.states.${p.status}`)} />
    </header>
  );
}

function Posts({ author, shown, picked, spread, setSpread, setParts, row }) {
  const { close } = useOverlays();
  return (
    <div className={s.rows}>
      {shown.map((p) => (
        <PostRow key={p.id} post={p} cover={p.cover} menu={about({ type: 'post', post: { id: p.id, title: p.title, cover: p.cover, publishedAt: p.publishedAt }, author, leave: () => close('index') })} picked={picked} open={spread.has(p.id)} handlers={row(p.id)}
          onOpen={() => setSpread((cur) => { const n = new Set(cur); if (!n.delete(p.id)) n.add(p.id); return n; })}
          onFile={(ids, on) => setParts(author.id, ids, on)} />
      ))}
    </div>
  );
}

function PostRow({ post, cover, menu, picked, open, handlers, onOpen, onFile }) {
  const t = useT();
  const fmt = useFormat();
  const ids = idsOf(post), n = ids.filter((id) => picked.has(id)).length;
  const { onKeyDown, ...pointer } = handlers;
  const done = (kind) => post.files.filter((f) => f.kind === kind && f.status === 'indexed').length, all = (kind) => post.files.filter((f) => f.kind === kind).length;
  return (
    <div className={s.item} data-post={post.id} data-open={open} {...menu}>
      <div className={s.row} data-on={n > 0} {...pointer}>
        <button type="button" role="checkbox" aria-checked={n === ids.length ? true : n ? 'mixed' : false} aria-label={post.title} className={s.tick} onKeyDown={onKeyDown}>
          <Tick state={tickState(n, ids.length)} size={16} />
        </button>
        <Picture src={cover} className={s.thumb} />
        <span className={s.title}>{post.title}</span>
        <span className={s.state} data-state={post.state}><i />{t(`indexing.states.${post.state}`)}</span>
        <button type="button" className={`${s.files} num`} aria-expanded={open} aria-label={t('indexing.showFiles')} onPointerDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); onOpen(); }}>
          {post.notes > 0 && <span data-full={post.status === 'indexed'} title={t('indexing.notesIn', { n: fmt.number(post.notes) })}><Icon name="note" size={14} />{fmt.number(post.notes)}</span>}
          {all('image') > 0 && <span data-full={done('image') === all('image')}><Icon name="image" size={14} />{done('image')}/{all('image')}</span>}
          {all('text') > 0 && <span data-full={done('text') === all('text')}><Icon name="file" size={14} />{done('text')}/{all('text')}</span>}
          <Icon name="chevron-down" size={14} className={s.chev} />
        </button>
        <time className={`${s.date} num`}>{fmt.dateNum(post.publishedAt)}</time>
      </div>
      {open && <FilesTray post={post} picked={picked} onPick={onFile} />}
    </div>
  );
}
