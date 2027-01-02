import { useLayoutEffect, useRef, useState } from 'react';
import { hasPreview, onDataEvent, previewUrl } from '../../bridge/index.js';
import { useT } from '../../i18n/index.jsx';
import { resolveArt } from '../art/banners/banners.js';
import { Icon } from '../icons/Icon.jsx';
import { useNarrow } from '../lib/useNarrow.js';
import s from './media.module.css';

const cx = (...a) => a.filter(Boolean).join(' ');

/** Images already shown in this session: they appear at once, without the fade. */
const shown = new Set();
onDataEvent((topic) => { if (topic === 'reset') shown.clear(); });
function remember(url) {
  shown.delete(url);
  shown.add(url);
  if (shown.size > 4096) shown.delete(shown.values().next().value);
}

// A single observer covers the wall and all expanded lists. React only
// needs an update when a resize crosses a thumbnail size boundary.
const frames = new WeakMap();
let observer;

// Measure the actual frame after layout, including its height for portrait cards.
// Keeping src unset until then avoids an extra request for the full-size original.
function usePreview(src, frame) {
  const original = resolveArt(src);
  const [measured, setMeasured] = useState(null);
  const managed = hasPreview(original);
  useLayoutEffect(() => {
    if (!managed) return;
    const el = frame.current;
    const update = (width, height) => {
      setMeasured(width && height ? previewUrl(original, Math.max(width, height) * window.devicePixelRatio) : null);
    };
    update(el.clientWidth, el.clientHeight);
    frames.set(el, update);
    observer ??= new ResizeObserver((entries) => {
      for (const { target, contentRect } of entries) frames.get(target)?.(contentRect.width, contentRect.height);
    });
    observer.observe(el);
    return () => { observer.unobserve(el); frames.delete(el); };
  }, [managed, frame, original]);
  return managed ? measured : original;
}

/**
 * An image that fades in once decoded. `focus` = { x, y } in 0–1 picks the crop.
 * An image already shown in this session appears at once: coming back to a page its covers are simply there, and a
 * cover morphing between pages (home card ↔ author banner, post card ↔ post cover) finds its other end visible.
 */
export function Picture({ src, alt = '', ratio, fit = 'cover', focus, className, imgClassName, eager, style, children, onLoad }) {
  const frame = useRef(null);
  const t = useT();
  const preferred = usePreview(src, frame);
  const [failed, setFailed] = useState(null);
  const fallback = failed && failed.preferred === preferred;
  const url = fallback && hasPreview(src) ? previewUrl(src, 400) : preferred;
  const broken = fallback && failed.url === url;
  const [there, setThere] = useState(() => (shown.has(url) ? { src, url } : null));         // what has been loaded
  // in a frame of another size the picture is fetched anew. Until that is there, the one from before is not taken away
  const before = there && there.src === src && there.url !== url ? there.url : null;
  const img = useRef(null);
  useLayoutEffect(() => {
    const el = img.current;
    if (shown.has(url) || (el?.complete && el.naturalWidth > 0)) { remember(url); setThere({ src, url }); }
  }, [src, url]);
  const look = { objectFit: fit, objectPosition: focus ? `${(focus.x * 100).toFixed(1)}% ${(focus.y * 100).toFixed(1)}%` : undefined };
  return (
    <div ref={frame} className={cx(s.pic, there?.url === url && s.loaded, className)} style={{ aspectRatio: ratio, ...style }}
      title={broken ? t('lightbox.broken') : undefined}>
      {before && !broken && <img key={before} src={before} alt="" className={cx(s.over, imgClassName)} draggable={false} style={look} />}
      {url && !broken && (
        <img
          key={url}
          ref={img}
          src={url}
          alt={alt}
          className={cx(before && s.over, imgClassName)}
          loading={eager ? 'eager' : 'lazy'}
          decoding="async"
          draggable={false}
          onLoad={async (e) => {
            const el = e.currentTarget;
            remember(url);
            onLoad?.(e);
            if (before) await el.decode().catch(() => { /* then it is drawn a moment later */ });
            if (img.current === el) setThere({ src, url });
          }}
          onError={() => { shown.delete(url); setFailed({ preferred, url }); }}
          style={look}
        />
      )}
      {children}
    </div>
  );
}

const TINTS = ['#c98b9a', '#7fa0b8', '#8fb39a', '#c9a46a', '#9a8cc0', '#c7866e'];
const tintOf = (name = '') => TINTS[[...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7) % TINTS.length];

export function Avatar({ src, name, size = 40, className, ring }) {
  const [failed, setFailed] = useState(null);
  const url = previewUrl(resolveArt(src), size * window.devicePixelRatio);
  return (
    <span className={cx(s.avatar, ring && s.ring, className)} style={{ width: size, height: size, '--tint': tintOf(name) }}>
      {url && failed !== url
        ? <img src={url} alt="" loading="lazy" decoding="async" draggable={false} onError={() => setFailed(url)} />
        : <span className={s.initial} style={{ fontSize: size * 0.42 }}>{(name || '?').trim().slice(0, 1).toUpperCase()}</span>}
    </span>
  );
}

/** Page numbers with gaps: 1 … 5 [6] 7 … 20; few: only as many as fit beside each other on a phone, 1 … [6] … 20 */
function pages(cur, n, few) {
  if (n <= (few ? 5 : 7)) return Array.from({ length: n }, (_, i) => i + 1);
  const out = [1], beside = few && cur > 2 && cur < n - 1 ? 0 : 1;
  const a = Math.max(2, cur - beside), b = Math.min(n - 1, cur + beside);
  if (a > 2) out.push('…a');
  for (let i = a; i <= b; i++) out.push(i);
  if (b < n - 1) out.push('…b');
  out.push(n);
  return out;
}

export function Pagination({ page, pageCount, onChange, labels }) {
  const narrow = useNarrow();
  if (pageCount <= 1) return null;
  return (
    <nav className={s.pager} aria-label={labels.nav}>
      <button type="button" className={s.pageArrow} disabled={page <= 1} onClick={() => onChange(page - 1)} aria-label={labels.prev}>
        <Icon name="chevron-left" size={17} />
      </button>
      {pages(page, pageCount, narrow).map((p) => (typeof p === 'string'
        ? <span key={p} className={s.pageGap}>…</span>
        : <button key={p} type="button" className={cx(s.page, 'num', p === page && s.pageOn)} aria-current={p === page ? 'page' : undefined} onClick={() => onChange(p)}>{p}</button>))}
      <button type="button" className={s.pageArrow} disabled={page >= pageCount} onClick={() => onChange(page + 1)} aria-label={labels.next}>
        <Icon name="chevron-right" size={17} />
      </button>
    </nav>
  );
}
