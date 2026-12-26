// What stands above the text of a post while it is written: cover, title, subtitle and dates. They sit in the post
// page's own frame and type, so the post looks the same before and after.
import { useEffect, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { bringIn, chooseFiles } from '../../lib/files.js';
import { Icon } from '../../icons/Icon.jsx';
import { DateField } from '../../components/calendar.jsx';
import { TextArea } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { FileDrop } from '../../components/filedrop.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import s from '../../pages/post/PostPage.module.css';

/**
 * The framed cover. picture: how it is shown · onChange(cover): makes it changeable — an upload (chosen, or dropped on
 * it) replaces it, null removes it. Without a cover there is a place to add one. onOpen: shows it large
 */
export function CoverFrame({ cover, picture, onChange, onOpen }) {
  const t = useT();
  const [over, setOver] = useState(false);
  const bring = async (chosen) => {
    if (!chosen) return;
    const { kind, file } = await bringIn(chosen, 'image');
    if (kind === 'image') onChange(file); else toast(t('editor.notPicture'), { tone: 'warn' });
  };
  if (!cover) return onChange ? <FileDrop kind="image" className={s.coverAdd} onFile={bring}><span><Icon name="image" size={19} />{t('editor.addCover')}</span></FileDrop> : null;
  const drop = onChange && {
    onDragOver: (e) => { e.preventDefault(); setOver(true); }, onDragLeave: () => setOver(false),
    onDrop: (e) => { e.preventDefault(); setOver(false); bring(e.dataTransfer.files[0]); },
  };
  return (
    <div className={s.coverFrame} data-over={over} style={{ '--ratio': cover.width && cover.height ? cover.width / cover.height : 1.9 }} {...drop}>
      {onOpen ? <button type="button" className={s.coverOpen} data-media={cover.id} onClick={onOpen} aria-label={t('gallery.view')}>{picture}</button> : picture}
      {onChange && (
        <div className={s.coverTools}>
          <button type="button" onClick={async () => bring((await chooseFiles('image'))[0])}><Icon name="image" size={17} />{t('post.changeCover')}</button>
          <Tooltip label={t('editor.removeCover')} placement="top"><button type="button" onClick={() => onChange(null)} aria-label={t('editor.removeCover')}><Icon name="trash" size={17} /></button></Tooltip>
        </div>
      )}
    </div>
  );
}

const withDay = (iso, day) => `${day}${iso.slice(10)}`;
const oneLine = (e) => e.target.value.replace(/\s*\n\s*/g, ' ');

/** Title, subtitle and dates. Enter moves on: from the title to the subtitle, and from there into the text (onDone). */
export function PostFields({ ref, draft, onChange, onDone, invalid }) {
  const t = useT();
  const subtitle = useRef(null);
  const onEnter = (next) => (e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); next(); } };
  return (
    <>
      <TextArea ref={ref} className={s.titleInput} rows={1} value={draft.title} invalid={invalid} placeholder={t('fields.title')} aria-label={t('fields.title')} data-autofocus=""
        onChange={(e) => onChange({ title: oneLine(e) })} onKeyDown={onEnter(() => subtitle.current.focus())} />
      {invalid && <p className={s.titleError} role="alert">{t('editor.required', { field: t('fields.title') })}</p>}
      <TextArea ref={subtitle} className={s.subtitleInput} rows={1} value={draft.subtitle} placeholder={t('fields.subtitle')} aria-label={t('fields.subtitle')}
        onChange={(e) => onChange({ subtitle: oneLine(e) })} onKeyDown={onEnter(onDone)} />
      <div className={s.meta}>
        {['publishedAt', 'archivedAt'].filter((k) => draft[k]).map((k) => {
          const label = t(k === 'publishedAt' ? 'fields.published' : 'fields.archived');
          return <span key={k} className={s.metaItem}>{label}<DateField value={draft[k]} label={label} onChange={(day) => onChange({ [k]: withDay(draft[k], day) })} /></span>;
        })}
      </div>
    </>
  );
}

/** Ctrl/Cmd S saves what is being written. Without a `save` the keys are left to the browser. */
export function useSaveKey(save) {
  const latest = useRef(save);
  latest.current = save;
  useEffect(() => {
    const onKey = (e) => { if (latest.current && (e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 's') { e.preventDefault(); latest.current(); } };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
}
