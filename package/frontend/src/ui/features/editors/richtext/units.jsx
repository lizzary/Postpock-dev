// The pictures, players, files and link cards in the text: as the reader will see them, with what can be changed
// about them in place. Each is rendered into its node view (views.js) through a portal.
import { memo, useContext, useEffect, useRef, useState } from 'react';
import { previewUrl } from '../../../../bridge/index.js';
import { useT } from '../../../../i18n/index.jsx';
import { hostOf } from '../../../lib/address.js';
import { chooseFiles } from '../../../lib/files.js';
import { BringFile } from '../useUploads.js';
import { isTouch } from '../../../lib/useNarrow.js';
import { Icon } from '../../../icons/Icon.jsx';
import { IconButton } from '../../../components/controls.jsx';
import { Attachment, AudioPlayer, LinkCard, VideoPlayer } from '../../../components/content.jsx';
import { FileDrop } from '../../../components/filedrop.jsx';
import { Picture } from '../../../components/media.jsx';
import content from '../../../components/content.module.css';
import { moveBlock } from './commands.js';
import { LinkPicker } from './LinkPicker.jsx';
import s from './RichEditor.module.css';

export const Unit = memo(function Unit({ unit, node }) {
  const Body = BODIES[node.type.name];
  return <Body unit={unit} {...node.attrs} />;
});

/** Enter in the field of a block goes on with the text under it. */
const goOn = (unit) => (e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); unit.leave(); } };

const BODIES = {
  image: function ImageUnit({ unit, file, caption }) {
    const t = useT();
    const ratio = file.width && file.height ? file.width / file.height : 1.5;
    return (
      <figure className={content.figure}>
        <div className={`${content.imgBtn} ${s.picture}`} style={{ '--ratio': ratio }}>
          <Picture src={file.url} alt={file.alt ?? file.name} ratio={`${file.width} / ${file.height}`} className={content.img} />
          <Tools unit={unit} replace="image" />
        </div>
        <input className={`${content.caption} ${s.caption}`} value={caption} onChange={(e) => unit.set({ caption: e.target.value })} onKeyDown={goOn(unit)} placeholder={t('editor.caption')} aria-label={t('editor.caption')} />
      </figure>
    );
  },
  video: ({ unit, file }) => <div className={s.framed}><VideoPlayer key={file.url} file={file} /><Tools unit={unit} replace="video" /></div>,
  audio: function AudioUnit({ unit, file, title }) {
    const t = useT();
    const field = <input className={s.bare} value={title} onChange={(e) => unit.set({ title: e.target.value })} onKeyDown={goOn(unit)} placeholder={file.name} aria-label={t('fields.title')} />;
    return <div className={s.framed}><AudioPlayer key={file.url} file={file} title={field} /><Tools unit={unit} replace="audio" /></div>;
  },
  file: ({ unit, file }) => <div className={s.framed}><Attachment file={file} bare /><Tools unit={unit} replace="file" /></div>,
  link_card: CardUnit,
};

/** Reordering, replacing and removing a block; quiet until the block is hovered or selected. */
function Tools({ unit, replace, onEdit }) {
  const t = useT();
  const bring = useContext(BringFile);
  const swapFile = async () => {
    const [chosen] = await chooseFiles(replace);
    if (!chosen) return;
    const file = await bring(chosen, replace);
    if (file) unit.set(replace === 'video' ? { file, posterId: null } : { file });
  };
  const move = (dir) => unit.session.run(moveBlock(dir, unit.getPos()));
  // with a finger: a text that is written in stays so
  return (
    <div className={s.tools} contentEditable={false} onMouseDown={(e) => { if (isTouch()) e.preventDefault(); }}>
      <span className={s.grip} data-grip=""><Icon name="grip" size={16} /></span>
      <IconButton icon="chevron-up" size="sm" label={t('editor.moveUp')} onClick={() => move(-1)} />
      <IconButton icon="chevron-down" size="sm" label={t('editor.moveDown')} onClick={() => move(1)} />
      {(replace || onEdit) && <IconButton icon={replace ? 'refresh' : 'link'} size="sm" label={replace ? t('common.replace') : t('editor.changeLink')} onClick={onEdit ?? swapFile} />}
      <IconButton icon="trash" size="sm" label={t('common.remove')} onClick={() => unit.remove()} />
    </div>
  );
}

/** A link card: first where it leads, then (for an address outside the library) what it says. */
function CardUnit({ unit, postId, href, title, description, image, missing }) {
  const t = useT();
  const bring = useContext(BringFile);
  const [choosing, setChoosing] = useState(false);
  const form = useRef(null);
  const asking = choosing || !(postId || href);
  // what is found makes the card taller: keep all of it in view
  useEffect(() => {
    if (!asking || !(unit.isNew || choosing)) return undefined;
    const ro = new ResizeObserver(() => form.current?.scrollIntoView({ block: 'nearest' }));
    ro.observe(form.current);
    return () => ro.disconnect();
  }, [asking, unit, choosing]);
  const point = (target, post) => {
    unit.set(post
      ? { postId: post.id, href: null, source: null, original: null, imageId: null, title: post.title, description: post.summary, image: post.cover?.url ?? null, missing: false }
      : { href: target.href, postId: null, source: null, original: null, missing: false, ...(postId ? { title: '', description: '', image: null, imageId: null } : {}) });
    setChoosing(false);
  };
  if (asking) {
    // a finished card keeps its link, an unfinished one goes
    const giveUp = () => { if (choosing) setChoosing(false); else unit.remove(); };
    return (
      <div className={content.cardRow}>
        <div ref={form} className={s.cardForm} onKeyDown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); giveUp(); } }}>
          <div className={s.cardHead}>
            <Icon name="link-card" size={16} />{t('editor.items.linkCard')}
            <IconButton icon="close" size="sm" label={choosing ? t('common.cancel') : t('common.remove')} onClick={giveUp} />
          </div>
          <LinkPicker onPick={point} autoFocus={unit.isNew || choosing} initial={choosing && href ? href : ''} />
        </div>
      </div>
    );
  }
  const tools = <Tools unit={unit} onEdit={() => setChoosing(true)} />;
  if (postId) return <div className={`${s.framed} ${s.framedCard}`}><LinkCard block={{ postId, title, description, image, missing }} bare />{tools}</div>;
  return (
    <div className={`${s.framed} ${s.framedCard}`}>
      <div className={content.cardRow}>
        <div className={`${content.card} ${s.cardEdit}`}>
          <FileDrop kind="image" label={t('editor.cardImage')} className={s.cardImage}
            onFile={async (f) => { const file = await bring(f, 'image'); if (file) unit.set({ image: file.url, imageId: file.id }); }}>
            {image ? <img src={previewUrl(image, 400)} alt="" /> : <Icon name="image" size={20} />}
          </FileDrop>
          <div className={content.cardText}>
            <input className={`${s.bare} ${s.cardTitle}`} value={title} onChange={(e) => unit.set({ title: e.target.value })} onKeyDown={goOn(unit)} placeholder={hostOf(href)} aria-label={t('editor.cardTitle')} />
            <textarea className={`${s.bare} ${s.cardText}`} rows={2} value={description} onChange={(e) => unit.set({ description: e.target.value })} placeholder={t('editor.cardDesc')} aria-label={t('editor.cardDesc')} />
            <span className={content.cardHost}><Icon name="link" size={13} />{hostOf(href)}</span>
          </div>
        </div>
      </div>
      {tools}
    </div>
  );
}
