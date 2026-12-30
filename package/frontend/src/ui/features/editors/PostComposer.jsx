// "Add post": a sheet of paper to write a new post on, laid out like the post it will become.
import { useEffect, useRef, useState } from 'react';
import { libraryActions, useAuthorList } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useLang, useT } from '../../../i18n/index.jsx';
import { dayKey } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import { Sheet } from '../../components/overlay.jsx';
import { AddOptionsButton } from '../indexing/AddOptions.jsx';
import { CoverFrame, PostFields, useSaveKey } from './PostFields.jsx';
import { RichEditor, toBlocks } from './richtext/index.js';
import { draftKey, isChanged, releaseDraft, useDraft } from './useDraft.js';
import { BringFile, useUploads } from './useUploads.js';
import page from '../../pages/post/PostPage.module.css';
import s from './PostComposer.module.css';

const blank = () => ({ title: '', subtitle: '', publishedAt: `${dayKey(new Date())}T12:00`, cover: undefined, body: [] });

export default function PostComposer({ authorId, ...props }) {
  return <Composer key={authorId} authorId={authorId} {...props} />;
}

function Composer({ open, onClose, authorId, nonce }) {
  const t = useT();
  const lang = useLang();
  const narrow = useNarrow();
  const { open: openOverlay } = useOverlays();
  const { data: authors } = useAuthorList();
  const author = authors?.find((a) => a.id === authorId);
  const { draft, begin, change, drop, restore } = useDraft(draftKey(authorId));
  const { bring, busy, progress } = useUploads(open, { draft, databaseId: author?.databaseId });
  const [tried, setTried] = useState(false);
  const [saving, setSaving] = useState(false);
  const title = useRef(null);
  const text = useRef(null);

  useEffect(() => { if (open) { begin(blank()); setTried(false); } }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps
  const untitled = !draft?.title.trim();
  const again = (label, before) => ({ label, onClick: () => { before?.(); openOverlay('addPost', { authorId }); } });

  /** Closing puts the draft aside; opening "Add post" for this author again goes on with it. */
  const close = () => {
    if (saving) return;
    if (isChanged(draft)) toast(t('editor.draftKept'), { icon: 'edit', action: again(t('editor.resume')) });
    else releaseDraft(draft);
    onClose();
  };
  const cancel = () => {
    drop();
    if (isChanged(draft)) toast(t('editor.draftDiscarded'), { icon: 'trash', action: again(t('common.undo'), () => restore(draft)), onDismiss: () => releaseDraft(draft) });
    else releaseDraft(draft);
    onClose();
  };
  const submit = async () => {
    setTried(true);
    if (untitled) { title.current.focus(); return; }
    if (saving || busy) return;
    setSaving(true);
    try {
      await libraryActions.createPost(authorId, {
        title: draft.title, subtitle: draft.subtitle, publishedAt: draft.publishedAt, cover: draft.cover ?? null,
        blocks: draft.body === draft.saved.body ? [] : toBlocks(draft.body),
      });
      releaseDraft(draft);
      drop();
      onClose();
    } catch {
      // The data layer reports the error. Keep the draft and all unclaimed uploads.
    } finally { setSaving(false); }
  };
  useSaveKey(open ? submit : null);
  if (!draft) return null;

  return (
    <Sheet open={open} onClose={close} label={t('editor.addPost')} className={s.frame}>
      <header className={s.head}>
        <span className={s.mark}><Icon name="edit" size={18} /></span>
        <h2 className={s.title}>{t('editor.addPost')}{author && <span className={s.for}>{author.name}</span>}</h2>
        <IconButton icon="close" label={t('common.close')} onClick={close} />
      </header>
      <div className={s.paper} inert={saving}>
        <BringFile value={bring}>
          <CoverFrame cover={draft.cover} onChange={(cover) => change({ cover: cover ?? undefined })} picture={draft.cover && <Picture src={draft.cover.url} ratio={`${draft.cover.width} / ${draft.cover.height}`} eager />} />
          <div className={`${page.titleBlock} ${s.fields}`}>
            <PostFields ref={title} draft={draft} onChange={change} onDone={() => text.current.focus()} invalid={tried && untitled} />
          </div>
          <RichEditor key={draft.id} ref={text} saved={draft.saved.body} body={draft.body} onChange={(body) => change({ body })} label={t('editor.content')} lang={lang} />
        </BringFile>
      </div>
      <footer className={s.foot}>
        <span className={s.index}><AddOptionsButton where="onCreate" placement="top-start" short={narrow} /></span>
        <Button variant="ghost" disabled={saving} onClick={cancel}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="plus" loading={saving || busy} disabled={saving || busy} onClick={submit}>{progress ?? t('editor.createPost')}</Button>
      </footer>
    </Sheet>
  );
}
