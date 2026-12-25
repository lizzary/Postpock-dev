// What a post is made of, as the reader sees it. The post page and the editor share these pieces and their styles, so
// a post looks the same while it is written.
import { useMemo, useRef, useState } from 'react';
import { libraryActions } from '../../bridge/index.js';
import { Link, paths } from '../../app/router.jsx';
import { useT } from '../../i18n/index.jsx';
import { useFormat } from '../lib/format.js';
import { hostOf } from '../lib/address.js';
import { resolveArt } from '../art/banners/banners.js';
import { Icon } from '../icons/Icon.jsx';
import { Button, IconButton } from './controls.jsx';
import { toast } from './feedback.jsx';
import { Picture } from './media.jsx';
import { CopyButton } from './share.jsx';
import s from './content.module.css';

// ------------------------------------------------------------------ text
/** The page has its title as h1, so the headings of a body start at h2. */
export const headingTag = (level) => `h${level + 1}`;

/** One stretch of text with its formatting. */
function Run({ run }) {
  let out = run.text;
  if (run.code) out = <code>{out}</code>;
  if (run.strike) out = <s>{out}</s>;
  if (run.underline) out = <u>{out}</u>;
  if (run.italic) out = <em>{out}</em>;
  if (run.bold) out = <strong>{out}</strong>;
  return run.size ? <span style={{ fontSize: run.size }}>{out}</span> : out;
}

/** Inline text. Neighbouring runs of one link become one link, whatever their formatting. */
function Inline({ runs }) {
  const groups = [];
  for (const run of runs) {
    const last = groups.at(-1);
    if (last && last.href === run.href && last.postId === run.postId) last.runs.push(run);
    else groups.push({ href: run.href, postId: run.postId, runs: [run] });
  }
  return groups.map((g, i) => {
    const text = g.runs.map((run, k) => <Run key={k} run={run} />);
    if (g.postId) return <Link key={i} to={paths.post(g.postId)} className={s.inLink}>{text}</Link>;
    if (g.href) return <a key={i} href={g.href} target="_blank" rel="noreferrer" className={s.exLink}>{text}<Icon name="arrow-up-right" size={13} /></a>;
    return <span key={i}>{text}</span>;
  });
}

function CodeBlock({ block }) {
  return (
    <div className={s.codeBlock}>
      <pre><code>{block.text}</code></pre>
      <div className={s.codeTools}>
        {block.language && <span className={s.codeLang}>{block.language}</span>}
        <CopyButton text={block.text} iconOnly className={s.codeCopy} />
      </div>
    </div>
  );
}

/** A text block: paragraph, heading, quote, list, code or divider. */
export function TextBlock({ block }) {
  switch (block.type) {
    case 'paragraph': return <p><Inline runs={block.children} /></p>;
    case 'heading': { const Tag = headingTag(block.level); return <Tag><Inline runs={block.children} /></Tag>; }
    case 'quote': return <blockquote><TextBlocks blocks={block.blocks} /></blockquote>;
    case 'list': {
      const Tag = block.ordered ? 'ol' : 'ul';
      return <Tag start={block.ordered && block.start > 1 ? block.start : undefined}>{block.items.map((item, i) => <li key={i}><TextBlocks blocks={item} /></li>)}</Tag>;
    }
    case 'code': return <CodeBlock block={block} />;
    case 'divider': return <hr />;
    default: return null;
  }
}
const TextBlocks = ({ blocks }) => blocks.map((b, i) => <TextBlock key={i} block={b} />);

// ------------------------------------------------------------------ pictures
/** A picture fits the text column, or is given more room when it is wide. */
export const isWide = (file) => !(file.width && file.height) || file.width / file.height >= 1.25;

export function Figure({ block, onOpen }) {
  const { file } = block;
  const ratio = file.width && file.height ? file.width / file.height : 1.5;
  return (
    <figure className={`${s.figure} ${isWide(file) ? s.wide : ''}`}>
      <button type="button" className={s.imgBtn} onClick={(e) => onOpen(e.currentTarget)} style={{ '--ratio': ratio }} aria-label={file.alt ?? file.name}>
        <Picture src={file.url} alt={file.alt ?? ''} ratio={`${file.width} / ${file.height}`} className={s.img} />
        <span className={s.zoomHint}><Icon name="expand" size={16} /></span>
      </button>
      {block.caption && <figcaption className={s.caption}>{block.caption}</figcaption>}
    </figure>
  );
}

// ------------------------------------------------------------------ video
export function VideoPlayer({ file }) {
  const t = useT();
  const fmt = useFormat();
  const ref = useRef(null);
  const box = useRef(null);
  const [state, setState] = useState({ playing: false, started: false, time: 0, dur: 0, muted: false });
  const v = () => ref.current;
  const toggle = () => { if (v().paused) v().play(); else v().pause(); };
  return (
    <div ref={box} className={s.video} data-playing={state.playing} data-started={state.started}>
      <video ref={ref} src={file.url} poster={resolveArt(file.poster)} preload="metadata" playsInline onClick={toggle}
        onPlay={() => setState((x) => ({ ...x, playing: true, started: true }))} onPause={() => setState((x) => ({ ...x, playing: false }))}
        onTimeUpdate={(e) => { const time = e.currentTarget.currentTime; setState((x) => ({ ...x, time })); }}
        onLoadedMetadata={(e) => {
          const el = e.currentTarget;
          // streamed recordings may not state their length: seek to the end once to learn it
          if (el.duration === Infinity) el.currentTime = 1e9;
          else { const dur = el.duration; setState((x) => ({ ...x, dur })); }
        }}
        onDurationChange={(e) => {
          const el = e.currentTarget;
          if (Number.isFinite(el.duration) && el.currentTime > el.duration - 0.05 && !state.started) el.currentTime = 0;
          if (Number.isFinite(el.duration)) { const dur = el.duration; setState((x) => ({ ...x, dur })); }
        }}
        onEnded={() => setState((x) => ({ ...x, playing: false }))} />
      {!state.started && (
        <button type="button" className={s.bigPlay} onClick={toggle} aria-label={t('post.play')}>
          <Icon name="play" size={28} />
        </button>
      )}
      <div className={s.controls}>
        <IconButton icon={state.playing ? 'pause' : 'play'} size="sm" tone="art" label={state.playing ? t('post.pause') : t('post.play')} onClick={toggle} />
        <span className={`${s.time} num`}>{fmt.duration(state.time)}</span>
        <Scrubber value={state.dur ? state.time / state.dur : 0} onSeek={(p) => { v().currentTime = p * (state.dur || 0); }} />
        <span className={`${s.time} num`}>{fmt.duration(state.dur)}</span>
        <IconButton icon={state.muted ? 'volume-off' : 'volume'} size="sm" tone="art" label={state.muted ? t('post.unmute') : t('post.mute')}
          onClick={() => { v().muted = !v().muted; setState((x) => ({ ...x, muted: v().muted })); }} />
        <IconButton icon="expand" size="sm" tone="art" label={t('post.fullscreen')} onClick={() => box.current.requestFullscreen?.()} />
      </div>
    </div>
  );
}

function Scrubber({ value, onSeek, className }) {
  const ref = useRef(null);
  const seek = (e) => { const r = ref.current.getBoundingClientRect(); onSeek(Math.max(0, Math.min(1, (e.clientX - r.left) / r.width))); };
  return (
    <div ref={ref} className={`${s.scrub} ${className ?? ''}`} role="slider" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(value * 100)} tabIndex={0}
      onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); seek(e); }}
      onPointerMove={(e) => { if (e.buttons) seek(e); }}
      onKeyDown={(e) => { if (e.key === 'ArrowRight') onSeek(Math.min(1, value + 0.05)); if (e.key === 'ArrowLeft') onSeek(Math.max(0, value - 0.05)); }}>
      <span className={s.scrubFill} style={{ transform: `scaleX(${value})` }} />
      <span className={s.scrubKnob} style={{ left: `${value * 100}%` }} />
    </div>
  );
}

// ------------------------------------------------------------------ audio
/** title: what the player is headed with (the editor passes a field). */
export function AudioPlayer({ file, title }) {
  const t = useT();
  const fmt = useFormat();
  const ref = useRef(null);
  const [st, setSt] = useState({ playing: false, time: 0, dur: 0 });
  const bars = useMemo(() => {
    let h = [...(file.id ?? file.name)].reduce((a, c) => (a * 33 + c.charCodeAt(0)) >>> 0, 5381);
    return Array.from({ length: 72 }, (_, i) => { h = (h * 1664525 + 1013904223) >>> 0; return 0.25 + 0.75 * Math.abs(Math.sin(i * 0.37)) * (0.45 + 0.55 * (h / 4294967296)); });
  }, [file.id, file.name]);
  const p = st.dur ? st.time / st.dur : 0;
  const toggle = () => { const a = ref.current; if (a.paused) a.play(); else a.pause(); };
  const seekAt = (e) => { const r = e.currentTarget.getBoundingClientRect(); ref.current.currentTime = ((e.clientX - r.left) / r.width) * (st.dur || 0); };
  return (
    <div className={s.audio} data-playing={st.playing}>
      <audio ref={ref} src={file.url} preload="metadata"
        onPlay={() => setSt((x) => ({ ...x, playing: true }))} onPause={() => setSt((x) => ({ ...x, playing: false }))} onEnded={() => setSt((x) => ({ ...x, playing: false }))}
        onTimeUpdate={(e) => { const time = e.currentTarget.currentTime; setSt((x) => ({ ...x, time })); }}
        onLoadedMetadata={(e) => { const dur = e.currentTarget.duration; setSt((x) => ({ ...x, dur })); }} />
      <div className={s.audioArt}>
        {file.cover && <img src={resolveArt(file.cover)} alt="" />}
        <button type="button" className={s.audioPlay} onClick={toggle} aria-label={st.playing ? t('post.pause') : t('post.play')}>
          <Icon name={st.playing ? 'pause' : 'play'} size={20} />
        </button>
      </div>
      <div className={s.audioMain}>
        <div className={s.audioHead}>
          <span className={s.audioTitle}>{title || file.name}</span>
          <span className={`${s.audioTime} num`}>{fmt.duration(st.time)} / {fmt.duration(st.dur)}</span>
        </div>
        <div className={s.wave} onPointerDown={seekAt} role="slider" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(p * 100)}>
          {bars.map((b, i) => <span key={i} style={{ height: `${b * 100}%` }} data-on={i / bars.length < p} />)}
        </div>
        <div className={s.audioFile}>{file.name}.{file.ext} · {fmt.bytes(file.size)}</div>
      </div>
    </div>
  );
}

// ------------------------------------------------------------------ attachments & link cards
const EXT_TINT = { zip: '#c99a4a', rar: '#c99a4a', '7z': '#c99a4a', psd: '#4f7fbf', clip: '#5f9a78', pdf: '#c46a5e', mp4: '#8a6fc0', mp3: '#c0708f' };

/** `bare`: without its actions (a file that is only just being added cannot be opened yet). */
export function Attachment({ file, bare }) {
  const t = useT();
  const fmt = useFormat();
  const open = async () => { await libraryActions.openFile(file.id); toast(t('post.opened'), { tone: 'ok', icon: 'file' }); };
  const reveal = async () => { await libraryActions.revealFile(file.id); toast(t('post.revealed'), { tone: 'ok', icon: 'folder-open' }); };
  return (
    <div className={s.file}>
      <span className={s.ext} style={{ '--tint': EXT_TINT[file.ext] ?? '#8a8f99' }}>
        <Icon name={file.ext === 'zip' ? 'archive' : 'file'} size={20} />
        <b>{file.ext}</b>
      </span>
      <div className={s.fileInfo}>
        <div className={s.fileName}>{file.name}.{file.ext}</div>
        <div className={`${s.fileSize} num`}>{fmt.bytes(file.size)}</div>
      </div>
      {!bare && (
        <>
          <Button variant="ghost" size="sm" icon="reveal" onClick={reveal}>{t('post.reveal')}</Button>
          <Button variant="secondary" size="sm" onClick={open}>{t('post.open')}</Button>
        </>
      )}
    </div>
  );
}

/** `bare`: only the card, without the link (in the editor a click selects it). */
export function LinkCard({ block, bare }) {
  const t = useT();
  if (block.missing) {
    return <div className={`${s.card} ${s.cardMissing}`}><Icon name="link" size={18} />{t('post.missing')}</div>;
  }
  const inner = (
    <>
      {block.image && <span className={s.cardImg}><img src={resolveArt(block.image)} alt="" draggable={false} /></span>}
      <span className={s.cardText}>
        <span className={s.cardTitle}>{block.title}</span>
        {block.description && <span className={`${s.cardDesc} clamp-2`}>{block.description}</span>}
        <span className={s.cardHost}>
          {block.postId ? <><Icon name="sparkle" size={13} />{t('post.inLibrary')}</> : <><Icon name="link" size={13} />{hostOf(block.href)}</>}
        </span>
      </span>
    </>
  );
  return (
    <div className={s.cardRow}>
      {bare ? <div className={s.card}>{inner}</div>
        : block.postId ? <Link to={paths.post(block.postId)} className={s.card}>{inner}</Link>
          : <a href={block.href} target="_blank" rel="noreferrer" className={s.card}>{inner}</a>}
    </div>
  );
}
