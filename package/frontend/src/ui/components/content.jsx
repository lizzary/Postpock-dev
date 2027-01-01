// What a post is made of, as the reader sees it. The post page and the editor share these pieces and their styles, so
// a post looks the same while it is written.
import { useMemo, useRef } from 'react';
import { Link, paths } from '../../app/router.jsx';
import { previewUrl } from '../../bridge/index.js';
import { useT } from '../../i18n/index.jsx';
import { useFormat } from '../lib/format.js';
import { hostOf } from '../lib/address.js';
import { tintOf } from '../lib/files.js';
import { useDownload } from '../lib/useDownload.js';
import { useGrip } from '../lib/useGrip.js';
import { useNarrow } from '../lib/useNarrow.js';
import { usePlayback } from '../lib/usePlayback.js';
import { resolveArt } from '../art/banners/banners.js';
import { Icon } from '../icons/Icon.jsx';
import { Button, IconButton } from './controls.jsx';
import { Picture } from './media.jsx';
import { CopyButton } from './share.jsx';
import { waveOf } from './wave.js';
import s from './content.module.css';

// ------------------------------------------------------------------ text
/** The page has its title as h1, so the headings of a body start at h2. */
export const headingTag = (level) => `h${level + 1}`;

/** One stretch of text with its formatting. */
export function Run({ run }) {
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
    if (g.runs[0].missing) return <span key={i}>{text}</span>;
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

/** star: what makes it a favorite, in its corner · menu: the menu of the right button (see lib/about.js); the same for all that follows */
export function Figure({ block, onOpen, star, menu }) {
  const { file } = block;
  const ratio = file.width && file.height ? file.width / file.height : 1.5;
  return (
    <figure className={`${s.figure} ${isWide(file) ? s.wide : ''}`} data-file={file.id}>
      <div className={s.frame} style={{ '--ratio': ratio }} data-keeps="" {...menu}>
        <button type="button" className={s.imgBtn} data-media={file.id} onClick={onOpen} aria-label={file.alt ?? file.name}>
          <Picture src={file.url} alt={file.alt ?? ''} ratio={`${file.width} / ${file.height}`} className={s.img} />
          <span className={s.zoomHint}><Icon name="expand" size={16} /></span>
        </button>
        {star}
      </div>
      {block.caption && <figcaption className={s.caption}>{block.caption}</figcaption>}
    </figure>
  );
}

// ------------------------------------------------------------------ what is played
const STEP = 0.05;               // of the whole, for an arrow key
const shareOf = ({ time, dur }) => (dur ? Math.min(1, time / dur) : 0);
/** How far a player is, to press or to drag. play: see usePlayback · children: what it looks like · scrolls: see useGrip */
function Scrubber({ play, className, scrolls, children }) {
  const t = useT();
  const { dur, held, seek, hold, release } = play, p = shareOf(play);
  const { line, bind } = useGrip({ dur, hold, release, scrolls });
  return (
    <div ref={line} className={className} role="slider" tabIndex={0} aria-label={t('lightbox.position')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(p * 100)} data-held={held} {...bind}
      onKeyDown={(e) => { const d = { ArrowRight: STEP, ArrowLeft: -STEP }[e.key]; if (d) seek((p + d) * dur); }}>
      {children}
    </div>
  );
}

// ------------------------------------------------------------------ video
/** onOpen({ time }): show it large, from where it is; without it the player can only fill the screen. */
export function VideoPlayer({ file, onOpen, star, menu }) {
  const t = useT();
  const fmt = useFormat();
  const box = useRef(null);
  const play = usePlayback({ known: file.duration }), { bind, playing, held, started, time, dur, muted, toggle, pause, set } = play;
  const p = shareOf(play);
  const enlarge = onOpen ? () => { pause(); onOpen({ time }); } : null;
  return (
    <div ref={box} className={s.video} data-playing={playing} data-held={held} data-started={started} data-media={onOpen ? file.id : undefined} data-file={file.id} data-keeps="" {...menu}>
      <video {...bind} src={file.url} poster={previewUrl(resolveArt(file.poster), 800)} preload="metadata" playsInline onClick={enlarge ?? toggle} />
      {!started && (
        <button type="button" className={s.bigPlay} onClick={enlarge ?? toggle} aria-label={t('post.play')}>
          <Icon name="play" size={28} />
        </button>
      )}
      <div className={s.controls}>
        <IconButton icon={playing ? 'pause' : 'play'} size="sm" tone="art" label={playing ? t('post.pause') : t('post.play')} onClick={toggle} />
        <span className={`${s.time} num`}>{fmt.duration(time)}</span>
        <Scrubber play={play} className={s.scrub}>
          <span className={s.scrubFill} style={{ transform: `scaleX(${p})` }} />
          <span className={s.scrubKnob} style={{ left: `${p * 100}%` }} />
        </Scrubber>
        <span className={`${s.time} num`}>{fmt.duration(dur)}</span>
        <IconButton icon={muted ? 'volume-off' : 'volume'} size="sm" tone="art" className={s.mute} label={muted ? t('post.unmute') : t('post.mute')} onClick={() => set({ muted: !muted })} />
        <IconButton icon="expand" size="sm" tone="art" label={t(enlarge ? 'multimedia.view' : 'post.fullscreen')} onClick={enlarge ?? (() => box.current.requestFullscreen?.())} />
      </div>
      {star}
    </div>
  );
}

// ------------------------------------------------------------------ audio
/** title: what the player is headed with (the editor passes a field) · onOpen({ time }): show it large, from where it is */
export function AudioPlayer({ file, title, onOpen, star, menu }) {
  const t = useT();
  const fmt = useFormat();
  const play = usePlayback({ known: file.duration }), { bind, playing, time, dur, toggle, pause } = play;
  const bars = useMemo(() => waveOf(file.id ?? file.name, 72), [file.id, file.name]);
  const p = shareOf(play);
  const enlarge = () => { pause(); onOpen({ time }); };
  return (
    <div className={s.audio} data-playing={playing} data-file={file.id} {...menu}>
      <audio {...bind} src={file.url} preload="metadata" />
      <div className={s.audioArt} data-media={onOpen ? file.id : undefined}>
        {file.cover && <img src={previewUrl(resolveArt(file.cover), 400)} alt="" />}
        <button type="button" className={s.audioPlay} onClick={toggle} aria-label={playing ? t('post.pause') : t('post.play')}>
          <Icon name={playing ? 'pause' : 'play'} size={20} />
        </button>
      </div>
      <div className={s.audioMain}>
        <div className={s.audioHead}>
          {onOpen ? <button type="button" className={s.audioTitle} onClick={enlarge}>{title || file.name}</button> : <span className={s.audioTitle}>{title || file.name}</span>}
          <span className={`${s.audioTime} num`}>{fmt.duration(time)} / {fmt.duration(dur)}</span>
          {star && <span className={s.quiet}>{star}</span>}
          {onOpen && <IconButton icon="expand" size="sm" label={t('multimedia.view')} className={s.audioOpen} onClick={enlarge} />}
        </div>
        <Scrubber play={play} className={s.wave} scrolls>
          {bars.map((b, i) => <span key={i} style={{ height: `${b * 100}%` }} data-on={i / bars.length < p} />)}
          <i className={s.waveKnob} style={{ left: `${p * 100}%` }} />
        </Scrubber>
        <div className={s.audioFile}>{file.name}{file.ext && `.${file.ext}`} · {fmt.bytes(file.size)}</div>
      </div>
    </div>
  );
}

// ------------------------------------------------------------------ attachments & link cards
/** `bare`: without its actions (a file that is only just being added is not in the library yet) · onOpen: for one that can be seen or heard here */
export function Attachment({ file, bare, onOpen, star, menu }) {
  const t = useT();
  const fmt = useFormat();
  const download = useDownload();
  const narrow = useNarrow();                            // there the name needs the room: what can be done has only its picture
  return (
    <div className={s.file} data-media={onOpen ? file.id : undefined} data-file={file.id} {...menu}>
      <span className={`${s.ext} typed`} style={{ '--tint': tintOf(file.ext) }}>
        <Icon name={file.ext === 'zip' ? 'archive' : 'file'} size={20} />
        <b>{file.ext}</b>
      </span>
      <div className={s.fileInfo}>
        <div className={s.fileName}>{file.name}{file.ext && `.${file.ext}`}</div>
        <div className={`${s.fileSize} num`}>{fmt.bytes(file.size)}</div>
      </div>
      {!bare && (
        <>
          {star && <span className={s.quiet}>{star}</span>}
          <Button variant={onOpen ? 'ghost' : 'secondary'} size="sm" icon="download" aria-label={t('common.download')} onClick={() => download(file.id)}>{narrow ? null : t('common.download')}</Button>
          {onOpen && <Button variant="secondary" size="sm" icon={narrow ? 'expand' : undefined} aria-label={t('multimedia.view')} onClick={onOpen}>{narrow ? null : t('multimedia.view')}</Button>}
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
      {block.image && <span className={s.cardImg}><img src={previewUrl(resolveArt(block.image), 400)} alt="" loading="lazy" decoding="async" draggable={false} /></span>}
      <span className={s.cardText}>
        <span className={s.cardTitle}>{block.title}</span>
        {block.description && <span className={`${s.cardDesc} clamp-2`}>{block.description}</span>}
        <span className={s.cardHost}>
          {block.postId ? <><Icon name="sparkle" size={13} />{t('post.inDatabase')}</> : <><Icon name="link" size={13} />{hostOf(block.href)}</>}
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
