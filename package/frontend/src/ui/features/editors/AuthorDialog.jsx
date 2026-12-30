import { useEffect, useRef, useState } from 'react';
import { libraryActions, previewUrl, useDatabases, usePlatforms } from '../../../bridge/index.js';
import { navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { DEFAULT_BANNERS, bannerUri, randomBanner, resolveArt } from '../../art/banners/banners.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Field, Segmented, Select, TextArea, TextInput } from '../../components/controls.jsx';
import { DatabaseSelect } from '../../components/database.jsx';
import { Dialog, Popover } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { useUploads } from './useUploads.js';
import s from './AuthorDialog.module.css';

const COVER_RATIO = 16 / 10;

/** New author (no `author`; platformId, databaseId: where they are suggested to go) or edit an existing one. */
export default function AuthorDialog({ open, onClose, author, platformId, databaseId, nonce }) {
  const t = useT();
  const { data: platforms } = usePlatforms();
  const [form, setForm] = useState(null);
  const [saving, setSaving] = useState(false);
  const [tried, setTried] = useState(false);
  const [bannerMenu, setBannerMenu] = useState(false);
  const bannerBtn = useRef(null);
  const bannerFile = useRef(null);
  const avatarFile = useRef(null);
  const coverFile = useRef(null);
  const uploads = useRef(new Map());
  const { several, primary } = useDatabases(), database = author?.databaseId ?? form?.databaseId ?? primary?.id;
  const { bring, busy, progress } = useUploads(open, { databaseId: database });
  const editing = !!author;
  const narrow = useNarrow();

  useEffect(() => {
    if (!open) return;
    const images = uploads.current;
    setTried(false);
    setForm(author
      ? { platformId: author.platformId, name: author.name, handle: author.handle ?? '', url: author.url ?? '', bio: author.bio ?? '', avatar: author.avatar, banner: author.banner, cover: author.cover, coverFocus: author.coverFocus ?? { x: 0.5, y: 0.5 } }
      : { platformId, databaseId, name: '', handle: '', url: '', bio: '', avatar: null, banner: randomBanner(), cover: null, coverFocus: { x: 0.5, y: 0.5 } });
    return () => {
      for (const img of images.values()) libraryActions.releaseImage(img.url);
      images.clear();
    };
  }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!form) return null;
  const set = (patch) => {
    for (const [key, img] of uploads.current) {
      if (key in patch && patch[key] !== img.url) {
        libraryActions.releaseImage(img.url);
        uploads.current.delete(key);
      }
    }
    setForm((f) => ({ ...f, ...patch }));
  };
  const platform = form.platformId ? platforms?.find((p) => p.id === form.platformId) : platforms?.[0];
  const nameMissing = !form.name.trim();
  const upload = async (input, key) => {
    const file = input.files?.[0];
    input.value = '';
    const img = await bring(file, 'image');
    if (!img) return;
    set({ [key]: img.url });
    uploads.current.set(key, img);
  };

  const submit = async () => {
    setTried(true);
    if (nameMissing || !platform || saving || busy) return;
    setSaving(true);
    const input = { ...form, platformId: platform.id, databaseId: database, ...Object.fromEntries(uploads.current) };
    try {
      const saved = editing ? await libraryActions.updateAuthor(author.id, input, author) : await libraryActions.createAuthor(input);
      for (const img of uploads.current.values()) libraryActions.releaseImage(img.url, true);
      uploads.current.clear();
      if (editing) toast(t('author.edit.saved'), { tone: 'ok' });
      else toast(t('editor.authorCreated', { name: saved.name }), { tone: 'ok', icon: 'user-plus' });
      onClose();
      if (!editing) navigate(paths.author(saved.id));
    } catch (error) {
      // The request reports the error. Keep the form and uploads for retry, unless that would save the author twice.
      if (error.code === 'mcpGrantFailed') onClose();
    } finally { setSaving(false); }
  };

  return (
    <Dialog open={open} onClose={onClose} dismissible={!saving} title={editing ? t('author.editProfile') : t('editor.newAuthor')} size="lg"
      footer={<>
        <Button variant="ghost" disabled={saving} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon={editing ? 'check' : 'user-plus'} disabled={saving || busy || !platform} loading={saving || busy} onClick={submit}>{busy ? progress : editing ? t('common.save') : t('editor.createAuthor')}</Button>
      </>}>
      <div className={s.preview}>
        <div className={s.banner}>
          <img src={previewUrl(resolveArt(form.banner), 800)} alt="" draggable={false} />
          <button ref={bannerBtn} type="button" className={s.overlayBtn} disabled={busy || saving} onClick={() => setBannerMenu((v) => !v)}>
            <Icon name="image" size={16} />{t('author.edit.banner')}
          </button>
        </div>
        <button type="button" className={s.avatarBtn} disabled={busy || saving} onClick={() => avatarFile.current.click()} aria-label={t('author.edit.avatar')}>
          <Avatar src={form.avatar} name={form.name || '?'} size={88} ring />
          <span className={s.avatarHover}><Icon name="camera" size={20} /></span>
        </button>
      </div>
      <input ref={bannerFile} type="file" accept="image/*" hidden onChange={(e) => upload(e.target, 'banner')} />
      <input ref={avatarFile} type="file" accept="image/*" hidden onChange={(e) => upload(e.target, 'avatar')} />
      <input ref={coverFile} type="file" accept="image/*" hidden onChange={(e) => upload(e.target, 'cover')} />

      <Popover open={bannerMenu} onClose={() => setBannerMenu(false)} anchor={bannerBtn} placement="bottom-end" label={t('fields.banner')}>
        <div className={s.bannerMenu}>
          <div className={s.menuTitle}>{t('fields.builtIn')}</div>
          <div className={s.bannerGrid}>
            {DEFAULT_BANNERS.map((id) => (
              <button key={id} type="button" className={s.bannerOpt} data-on={form.banner === `default:${id}`} onClick={() => { set({ banner: `default:${id}` }); setBannerMenu(false); }}>
                <img src={bannerUri(id)} alt="" />
              </button>
            ))}
          </div>
          <Button size="sm" icon="upload" className={s.menuUpload} onClick={() => { setBannerMenu(false); bannerFile.current.click(); }}>{t('common.upload')}</Button>
        </div>
      </Popover>

      <div className={s.fields}>
        <Field label={t('fields.platform')}>
          <Select value={platform?.id} onChange={(v) => set({ platformId: v })} label={t('fields.platform')}
            options={(platforms ?? []).map((p) => ({ value: p.id, label: p.name }))} />
        </Field>
        {several && !editing && (
          <Field label={t('fields.database')}>
            <DatabaseSelect value={database} onChange={(id) => set({ databaseId: id })} />
          </Field>
        )}
        <Field label={t('fields.name')} error={tried && nameMissing ? t('editor.required', { field: t('fields.name') }) : null}>
          <TextInput value={form.name} onChange={(e) => set({ name: e.target.value })} invalid={tried && nameMissing} data-autofocus />
        </Field>
        <Field label={t('fields.handle')}>
          <TextInput value={form.handle} onChange={(e) => set({ handle: e.target.value })} spellCheck={false} />
        </Field>
        <Field label={t('fields.url')}>
          <TextInput value={form.url} onChange={(e) => set({ url: e.target.value })} spellCheck={false}
            placeholder={platform?.site ? (form.handle ? (platform.authorUrl || platform.site).replace('{handle}', form.handle) : platform.site) : 'https://'} />
        </Field>
        <Field label={t('fields.bio')} className={s.wide}>
          <TextArea value={form.bio} onChange={(e) => set({ bio: e.target.value })} rows={3} />
        </Field>
        <Field label={t('fields.cover')} className={s.wide}
          aside={<Segmented size="sm" value={form.cover ? 'custom' : 'auto'} label={t('fields.cover')}
            onChange={(v) => { if (!busy && !saving) v === 'auto' ? set({ cover: null }) : coverFile.current.click(); }}
            options={[{ value: 'auto', label: t(narrow ? 'fields.coverAutoShort' : 'fields.coverAuto') }, { value: 'custom', label: t('common.upload') }]} />}>
          <CoverPicker form={form} set={set} />
        </Field>
      </div>
    </Dialog>
  );
}

/** Choose the card cover: a 16:10 frame dragged over the banner, or the uploaded cover as it will look. */
function CoverPicker({ form, set }) {
  const box = useRef(null);
  const [ratio, setRatio] = useState(3);
  const drag = useRef(null);
  const src = previewUrl(resolveArt(form.cover ?? form.banner), 800);
  const f = form.coverFocus;
  const horizontal = ratio >= COVER_RATIO;
  const fw = horizontal ? COVER_RATIO / ratio : 1, fh = horizontal ? 1 : ratio / COVER_RATIO;
  // Everything moves by transform only (no layout, no repaint of the dimming): the frame slides over a dimmed copy
  // of the banner and shows the bright banner through itself, shifted the opposite way.
  const frame = { width: `${fw * 100}%`, height: `${fh * 100}%`, transform: `translate(${(f.x * (1 - fw) / fw) * 100}%, ${(f.y * (1 - fh) / fh) * 100}%)` };
  const inner = { width: `${100 / fw}%`, height: `${100 / fh}%`, transform: `translate(${-f.x * (1 - fw) * 100}%, ${-f.y * (1 - fh) * 100}%)` };

  // pointer events can outpace the screen: apply at most one update per frame
  const pending = useRef(null);
  const raf = useRef(0);
  useEffect(() => () => cancelAnimationFrame(raf.current), []);
  const move = (e) => {
    if (!drag.current) return;
    const r = drag.current.rect;
    const dx = (e.clientX - drag.current.x) / r.width, dy = (e.clientY - drag.current.y) / r.height;
    pending.current = {
      x: fw < 1 ? Math.max(0, Math.min(1, drag.current.fx + dx / (1 - fw))) : 0.5,
      y: fh < 1 ? Math.max(0, Math.min(1, drag.current.fy + dy / (1 - fh))) : 0.5,
    };
    if (!raf.current) raf.current = requestAnimationFrame(() => { raf.current = 0; set({ coverFocus: pending.current }); });
  };
  return (
    <div className={s.cover}>
      {form.cover ? (
        <div className={s.coverResult}><img src={src} alt="" /></div>
      ) : (
        <>
          <div ref={box} className={s.cropBox} style={{ aspectRatio: ratio }}>
            <img src={src} alt="" draggable={false} onLoad={(e) => setRatio(e.currentTarget.naturalWidth / e.currentTarget.naturalHeight || 3)} />
            <span className={s.cropDim} />
            <div className={s.cropFrame} style={frame}
              onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); drag.current = { x: e.clientX, y: e.clientY, fx: f.x, fy: f.y, rect: box.current.getBoundingClientRect() }; }}
              onPointerMove={move} onPointerUp={() => { drag.current = null; }} onPointerCancel={() => { drag.current = null; }}>
              <img src={src} alt="" draggable={false} className={s.cropInner} style={inner} />
              <span className={s.cropGrip}><Icon name="grip" size={16} /></span>
            </div>
          </div>
          <div className={s.coverResult}>
            <img src={src} alt="" style={{ objectPosition: `${f.x * 100}% ${f.y * 100}%` }} />
          </div>
        </>
      )}
    </div>
  );
}
