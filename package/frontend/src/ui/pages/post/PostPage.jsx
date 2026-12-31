import { ViewTransition, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { libraryActions, useAuthorIndex, usePost } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { Link, leave, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { deferred, useDeferred, warm } from '../../lib/deferred.js';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { isTouch, useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { Dialog, Portal } from '../../components/overlay.jsx';
import { useDeletePosts } from '../../features/deletion/useDeletePosts.js';
import { StarButton } from '../../features/favorites/Star.jsx';
import { useBrought } from '../../features/lightbox/showInPost.js';
import { usePostLightbox } from '../../features/lightbox/usePostLightbox.js';
import { CoverFrame, PostFields, useSaveKey } from '../../features/editors/PostFields.jsx';
import { draftKey, isChanged, releaseDraft, useDraft } from '../../features/editors/useDraft.js';
import { BringFile, useUploads } from '../../features/editors/useUploads.js';
import { NotFound } from '../../layout/PageStates.jsx';
import { PostBody } from './PostBody.jsx';
import s from './PostPage.module.css';

const richText = deferred(() => import('../../features/editors/richtext/index.js'));

export function PostPage({ id }) {
  const t = useT();
  const [deleting, setDeleting] = useState(false);
  const post = useKept(usePost(id), deleting);
  const under = useNarrow() && !!post?.cover;                                      // on a phone the cover reaches up behind the bar
  usePageMeta(post
    ? { scope: 'author', authorId: post.authorId, platformId: post.platformId, postId: id, postDay: post.publishedAt.slice(0, 10), overArt: under, artHeight: under ? 250 : 0,
        crumbs: [{ label: post.platform.name }, { label: post.author.name, to: paths.author(post.authorId) }] }
    : { scope: 'home', overArt: false, artHeight: 0 });
  const viewed = useRef(null);
  useEffect(() => {
    if (post?.id && viewed.current !== id) {
      viewed.current = id;
      libraryActions.recordView(id);
    }
  }, [id, post?.id]);
  if (!post) return <NotFound title={t('post.notFound')} />;
  return <PostView key={id} post={post} deleting={deleting} onDeleting={setDeleting} />;
}

/** The post, to read or (with a draft open) to edit as a whole, in the same place. */
function PostView({ post, deleting, onDeleting }) {
  const index = useAuthorIndex(post.authorId).data?.states[post.id];
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const { draft, begin, change, drop, close, restore, isKept } = useDraft(draftKey(post.authorId, post.id));
  const editor = useDeferred(richText, !!draft);
  const editing = !!(draft && editor);
  const [saving, setSaving] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [resending, setResending] = useState(null);
  const { bring, busy, progress } = useUploads(editing, { draft, databaseId: post.author.databaseId });
  const page = useRef(null);
  const title = useRef(null);
  const text = useRef(null);
  const [actions, actionsAway] = useOutOfView();
  useEffect(() => warm([richText]), []);

  // ---------------------------------------------------------------- between reading and editing
  // the two modes are not equally tall: what was at the top of the view is put back there after the switch
  const place = useRef(null);
  const keepPlace = () => { if (page.current) place.current = placeOf(page.current); };
  const startEdit = (source = post) => {
    keepPlace();
    const { title, subtitle, publishedAt, archivedAt, revision, blocks } = source;
    begin({ title, subtitle, publishedAt, archivedAt, revision, cover: undefined, body: blocks });
  };
  const was = useRef(editing);
  useLayoutEffect(() => {
    if (was.current === editing) return;
    was.current = editing;
    const at = place.current;
    place.current = null;
    // the editor's pictures and players are filled in right after this commit, and only then is the text as tall as it
    // will be; a microtask comes after that, and still before anything is drawn
    queueMicrotask(() => {
      if (!page.current) return;
      // with a finger the caret goes where the text is touched, and the keyboard waits for that
      if (editing && !isTouch() && at) text.current.focus(at.index);
      else if (editing && !isTouch()) {
        title.current.focus({ preventScroll: true });
        title.current.setSelectionRange(-1, -1);
        title.current.scrollIntoView({ behavior: 'smooth', block: 'center' });
      }
      if (at) window.scrollBy(0, (bodyOf(page.current).children[at.index]?.getBoundingClientRect().top ?? at.top) - at.top);
    });
  }, [editing]);

  const cancel = () => {
    keepPlace();
    if (isChanged(draft)) toast(t('editor.changesDiscarded'), { icon: 'undo', onDismiss: () => releaseDraft(draft), action: { label: t('common.undo'), onClick: () => {
      if (page.current) keepPlace(); else navigate(paths.post(post.id));      // still here, or gone on in the meantime
      restore(draft);
    } } });
    else releaseDraft(draft);
    drop(); close();
  };
  const save = async (choice) => {
    if (saving || busy || !draft.title.trim()) return;
    if (!isChanged(draft)) { keepPlace(); releaseDraft(draft); drop(); close(); return; }
    setSaving(true);
    try {
      let revision = draft.saved.revision;
      if (choice) {
        const latest = await libraryActions.findPost(post.id);
        if (!latest) { toast(t('post.notFound'), { tone: 'warn' }); return; }
        setConflict(false);
        if (choice === 'reload') { releaseDraft(draft); drop(); startEdit(latest); return; }
        revision = latest.revision;
      }
      const saved = await libraryActions.updatePost(post.id, {
        revision, title: draft.title.trim(), subtitle: draft.subtitle.trim(), publishedAt: draft.publishedAt, archivedAt: draft.archivedAt, cover: draft.cover,
        ...(draft.body === draft.saved.body ? {} : { blocks: editor.toBlocks(draft.body) }),
        onProgress: (value) => setResending(`${Math.round(value * 100)}%`),
      });
      if (!saved) { toast(t('post.notFound'), { tone: 'warn' }); return; }
      keepPlace(); drop(); close();
      if (!saved.taskId) { releaseDraft(draft); toast(t('post.saved'), { tone: 'ok' }); return; }
      const code = await saved.done;
      if (code !== 'conflict') { releaseDraft(draft); return; }
      // The server checks the revision again after preparing newly uploaded files.
      if (!isKept()) restore(draft);
      if (page.current) setConflict(true);
      else toast(t('editor.conflict'), { tone: 'warn', action: { label: t('editor.resume'), onClick: () => navigate(paths.post(post.id)) } });
    } catch (err) {
      if (err.code === 'conflict') setConflict(true);
    } finally { setSaving(false); setResending(null); }
  };
  useSaveKey(editing && !conflict ? save : null);
  useLayoutEffect(() => {
    document.documentElement.toggleAttribute('data-editing', editing);
    return () => document.documentElement.removeAttribute('data-editing');
  }, [editing]);
  // leaving with unsaved changes loses nothing: they wait for the reader to come back
  useEffect(() => {
    if (!editing) return undefined;
    const onLeave = () => { if (isKept()) toast(t('editor.changesKept'), { icon: 'edit', action: { label: t('editor.resume'), onClick: () => navigate(paths.post(post.id)) } }); };
    window.addEventListener('hashchange', onLeave);
    return () => window.removeEventListener('hashchange', onLeave);
  }); // every render: isKept and t are those of the moment

  const deletePosts = useDeletePosts();
  /** Deleted, there is nothing here any more: back to where the post was opened from. Undone, it is opened again, or stays if it was not left yet. */
  const remove = async () => {
    let done = false;
    onDeleting(true);
    try { done = await deletePosts([post], () => { onDeleting(false); navigate(paths.post(post.id)); }); } finally { if (!done) onDeleting(false); }
    if (done) leave(paths.author(post.authorId), () => true);
  };

  const view = usePostLightbox(post.id);
  useBrought(post.id, view);
  const cover = editing && draft.cover !== undefined ? draft.cover : post.cover;
  const c = post.counts;
  const menu = editing || saving ? null : about({
    type: 'post', here: true, post: { id: post.id, title: post.title, cover: post.cover?.url ?? null, publishedAt: post.publishedAt }, author: post.author,
    also: [[{ icon: 'edit', label: t('post.edit'), onClick: () => startEdit() }], [{ icon: 'trash', label: t('deletion.post'), danger: true, onClick: remove }]],
  });
  return (
    <BringFile value={bring}>
    <div ref={page} className={`${s.page} ${editing ? s.editing : ''}`} data-covered={!!cover} inert={(saving && editing) || deleting} {...menu}>
      <header className={s.head}>
        <CoverFrame cover={cover} onChange={editing ? (next) => change({ cover: next }) : undefined} picture={cover && (
          <ViewTransition name={`post-art-${post.id}`} share="morph">
            <Picture src={cover.url} ratio={`${cover.width || 19} / ${cover.height || 10}`} className={s.cover} eager />
          </ViewTransition>
        )} />

        <div className={s.titleBlock}>
          <div className={s.byline}>
            <Link to={paths.author(post.authorId)} className={s.author}>
              <Avatar src={post.author.avatar} name={post.author.name} size={26} />
              <span>{post.author.name}</span>
            </Link>
            <span className={s.platform}><PlatformMark platform={post.platform} size={16} />{post.platform.name}</span>
            <DatabaseTag id={post.author.databaseId} className={s.database} />
            {!editing && <StarButton id={post.id} className={s.star} />}
          </div>
          {editing ? <PostFields ref={title} draft={draft} onChange={change} onDone={() => text.current.focus()} invalid={!draft.title.trim()} /> : (
            <>
              <h1 className={s.title}>{post.title}</h1>
              {post.subtitle && <p className={s.subtitle}>{post.subtitle}</p>}
              <div className={s.meta}>
                <span className={s.metaItem}><Icon name="calendar" size={15} />{t('post.published', { date: fmt.date(post.publishedAt) })}</span>
                <span className={s.metaItem}><Icon name="archive" size={15} />{t('post.archived', { date: fmt.date(post.archivedAt) })}</span>
                <span className={`${s.metaItem} ${s.muted}`}>
                  {c.images > 0 && <span><Icon name="image" size={14} />{c.images}</span>}
                  {c.videos > 0 && <span><Icon name="video" size={14} />{c.videos}</span>}
                  {c.audio > 0 && <span><Icon name="audio" size={14} />{c.audio}</span>}
                  {c.files > 0 && <span><Icon name="file" size={14} />{c.files}</span>}
                  <span className="num">{fmt.bytes(post.size)}</span>
                </span>
              </div>
              {post.hidden && (
                <div className={s.only}>
                  <Icon name="cloud-off" size={20} />
                  <p><b>{t('post.onlyTitle')}</b>{t('post.onlyBody', { platform: post.platform.name })}</p>
                </div>
              )}
              <div ref={actions} className={s.actions}>
                <Button icon="edit" onClick={() => startEdit()} disabled={saving} loading={!!draft || saving}>{t('post.edit')}</Button>
                <Button icon="export" onClick={() => open('export', { scope: 'author', authorId: post.authorId, postId: post.id, postDay: post.publishedAt.slice(0, 10) })}>{t('bar.export')}</Button>
                {index && <Button variant="ghost" icon="index" className={s.index} data-state={index} onClick={() => open('index', { authorId: post.authorId, postId: post.id })}>{t(`indexing.states.${index}`)}</Button>}
                <Button variant="ghost" icon="trash" className={s.delete} loading={deleting} disabled={saving} onClick={remove}>{t('common.delete')}</Button>
              </div>
            </>
          )}
        </div>
      </header>

      {editing
        ? <editor.RichEditor key={draft.id} ref={text} saved={draft.saved.body} body={draft.body} onChange={(body) => change({ body })} label={t('editor.content')} lang={post.lang === 'zh' ? 'zh-CN' : post.lang} />
        : <PostBody post={post} onView={view} />}

      {!editing && (post.newer || post.older) && (
        <nav className={s.neighbors}>
          {[['newer', post.newer, 'arrow-left'], ['older', post.older, 'arrow-right']].map(([k, p, icon]) => (p ? (
            <Link key={k} to={paths.post(p.id)} className={`${s.neighbor} ${s[k]}`}>
              <Picture src={p.cover?.url} className={s.nCover} />
              <span className={s.nText}>
                <span className={s.nKicker}>{k === 'newer' && <Icon name={icon} size={14} />}{t(`post.${k}`)}{k === 'older' && <Icon name={icon} size={14} />}</span>
                <span className={s.nTitle}>{p.title}</span>
                <span className={s.nDate}>{fmt.date(p.publishedAt)}</span>
              </span>
            </Link>
          ) : <span key={k} />))}
        </nav>
      )}

      {editing ? (
        <Portal>
          <div className={s.saveBar}>
            <span className={s.saveLabel}><Icon name="edit" size={15} />{t('post.edit')}</span>
            <Button variant="ghost" onClick={cancel} disabled={saving}>{t('common.cancel')}</Button>
            <Button variant="primary" icon="check" loading={saving || busy} disabled={saving || busy || !draft.title.trim()} onClick={() => save()}>{progress ?? resending ?? t('common.save')}</Button>
          </div>
        </Portal>
      ) : actionsAway && (
        // further down a long post the edit button comes along, and starts at the place that is being read
        <Portal><Button className={s.editHere} icon="edit" onClick={() => startEdit()} disabled={saving} loading={!!draft || saving}>{t('post.edit')}</Button></Portal>
      )}
    </div>
    <Dialog open={conflict && editing} onClose={() => setConflict(false)} dismissible={!saving} title={t('editor.conflict')}
      footer={<>
        <Button variant="ghost" disabled={saving} onClick={() => save('reload')}>{t('editor.reload')}</Button>
        <Button variant="danger" disabled={saving} onClick={() => save('overwrite')}>{t('editor.overwrite')}</Button>
      </>}>
      <p>{t('editor.conflictHint')}</p>
    </Dialog>
    </BringFile>
  );
}

/** The element that holds the blocks of the body: the article, or the editor's text. */
const bodyOf = (page) => page.querySelector('article, [role="textbox"][contenteditable]');
/** The block at the top of the view and where it stands, or null while the head of the page is still in view. */
function placeOf(page) {
  const line = 170, blocks = [...bodyOf(page).children];
  const index = blocks.findIndex((el) => el.getBoundingClientRect().bottom > line);
  return index < 0 || blocks[0].getBoundingClientRect().top > line ? null : { index, top: blocks[index].getBoundingClientRect().top };
}

/** → [ref, isAbove]: has the element been scrolled out over the top of the window? */
function useOutOfView() {
  const [el, ref] = useState(null);
  const [away, setAway] = useState(false);
  useEffect(() => {
    if (!el) { setAway(false); return undefined; }
    // everything below the window counts as in view, so that a jump past the element is noticed as well
    const io = new IntersectionObserver(([e]) => setAway(!e.isIntersecting), { rootMargin: '0px 0px 1000000px 0px' });
    io.observe(el);
    return () => io.disconnect();
  }, [el]);
  return [ref, away];
}
