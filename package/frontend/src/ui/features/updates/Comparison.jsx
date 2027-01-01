import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { useUpdate } from '../../../bridge/index.js';
import { useLang, useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { tintOf } from '../../lib/files.js';
import { calm, pointOut } from '../../lib/motion.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Segmented } from '../../components/controls.jsx';
import { Run } from '../../components/content.jsx';
import { Empty, Spinner } from '../../components/feedback.jsx';
import { Picture } from '../../components/media.jsx';
import { useChanged } from '../sync/syncHooks.js';
import { Viewer } from './Viewer.jsx';
import { useFacts } from './updateHooks.js';
import s from './Comparison.module.css';

const AROUND = 2;                // lines that stay beside a change, so that one can see where it is
const FOLDED = 4;                // fewer than these in a row are not worth folding away
/** What a change is, for its colour: what is moved or only laid out in another way is neither more nor less. */
const TONE = { changed: 'changed', removed: 'removed', added: 'added', away: 'moved', here: 'moved', format: 'format' };
const SIGN = { removed: '−', added: '+', away: '↗', here: '↘', format: '≈' };

/**
 * The rows as they are shown: stretches of unchanged ones are folded, each until somebody unfolds it. Neighbours that
 * changed are one place to go to. → [{ row, i, hunk: at the first row of such a place its number } | { fold: [from, to] }]
 */
function fold(rows, opened) {
  const near = new Uint8Array(rows.length);
  rows.forEach((row, i) => { if (row.kind !== 'same') near.fill(1, Math.max(0, i - AROUND), i + AROUND + 1); });
  const out = [];
  let hunk = 0;
  for (let i = 0, end; i < rows.length; i = end) {
    end = i + 1;
    while (end < rows.length && near[end] === near[i]) end++;
    if (!near[i] && end - i >= FOLDED && !opened.has(i)) { out.push({ fold: [i, end] }); continue; }
    for (let k = i; k < end; k++) out.push({ row: rows[k], i: k, hunk: rows[k].kind !== 'same' && (!k || rows[k - 1].kind === 'same') ? hunk++ : undefined });
  }
  return out;
}

const sizeOf = (line) => (!line ? 0 : line.type === 'media' ? 90 : Math.max(14, Math.min(900, line.text?.length ?? 14)));

/**
 * What an update does to a post: what has to be known about it first, and then the post from top to bottom, with every line
 * that goes, comes or changes.
 * split: both versions beside each other instead of in one · onSplit(on), without it there is no room for that
 * fetching: the post is being fetched once more · deciding: the buttons for this one post, if they belong up here
 */
export function Comparison({ update, split, onSplit, fetching, onAgain, deciding }) {
  const t = useT();
  const fmt = useFormat();
  const { facts } = useFacts();
  const small = useSmall();
  const { data: u, error, refetch } = useUpdate(update);
  const scroller = useRef(null), ribbon = useRef(null);
  const [opened, setOpened] = useState(() => new Set());
  const [viewing, setViewing] = useState(null);          // { before, after }: files that are looked at large
  useEffect(() => { setOpened(new Set()); }, [u?.id]);
  const parts = useMemo(() => u && fold(u.rows, opened), [u, opened]);
  if (!u) return <section className={s.pane}>{error ? <div className={s.center}><Empty title={errorText(t, error)} action={<Button icon="refresh" onClick={refetch}>{t('common.retry')}</Button>} /></div> : <div className={s.center} role="status" aria-label={t('common.loading')}><Spinner size={22} /></div>}</section>;

  const show = (el) => {
    if (!el) return;
    const top = el.getBoundingClientRect().top - scroller.current.getBoundingClientRect().top - ribbon.current.offsetHeight - 28;
    scroller.current.scrollBy({ top, behavior: calm() ? 'auto' : 'smooth' });
    pointOut(el);
  };
  /** To the next change that is not in view yet, or back to the one before. */
  const go = (way) => {
    const edge = ribbon.current.getBoundingClientRect().bottom + 30, all = [...scroller.current.querySelectorAll('[data-hunk]')];
    const at = all.map((el) => el.getBoundingClientRect().top - edge);
    show(way > 0 ? all.find((_, i) => at[i] > 6) ?? all.at(-1) : all.findLast((_, i) => at[i] < -6) ?? all[0]);
  };
  const hunks = parts.filter((p) => p.hunk !== undefined).length;
  const view = (before, after) => setViewing({ before, after });
  const lines = { split: split && !small, view };
  return (
    <section className={s.pane} onKeyDown={(e) => { if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === 'n' || e.key === 'p') && hunks) { e.preventDefault(); go(e.key === 'n' ? 1 : -1); } }}>
      <div ref={scroller} className={s.scroll} tabIndex={-1} data-autofocus="">
        <header className={s.head}>
          <div className={s.headText}>
            <h3>{u.before.title}</h3>
            <p className={s.meta}>{t('updates.fetchedAt', { date: fmt.relative(u.fetchedAt) })} · {facts(u.difference).join(' · ')}</p>
          </div>
          {deciding && <div className={s.deciding}>{deciding}</div>}
        </header>
        <Notices update={u} fetching={fetching} onAgain={onAgain} onView={view} />
        <div ref={ribbon} className={s.tools}>
          <Ribbon rows={u.rows} onGo={(i) => show(scroller.current.querySelector(`[data-hunk="${i}"]`))} />
          {hunks > 1 && (
            <span className={s.nav}>
              <span className="num">{t('updates.changes', { n: hunks })}</span>
              <IconButton icon="chevron-up" size="sm" label={`${t('updates.previous')} (P)`} onClick={() => go(-1)} />
              <IconButton icon="chevron-down" size="sm" label={`${t('updates.next')} (N)`} onClick={() => go(1)} />
            </span>
          )}
          {onSplit && <Segmented size="sm" label={t('updates.layout')} value={split ? 'split' : 'one'} onChange={(v) => onSplit(v === 'split')} options={[{ value: 'one', label: t('updates.unified') }, { value: 'split', label: t('updates.split') }]} />}
        </div>
        <div className={s.post} lang={u.after.lang || undefined} data-split={lines.split}>
          {lines.split && <div className={s.sides}><span>{t('updates.current')}</span><span>{t('updates.proposed')}</span></div>}
          <Fields update={u} {...lines} />
          <div>
            {parts.map((part) => (part.fold
              ? <Fold key={`fold ${part.fold[0]}`} rows={u.rows.slice(...part.fold)} onOpen={() => setOpened((cur) => new Set([...cur, part.fold[0]]))} />
              : <Change key={part.i} row={part.row} hunk={part.hunk} {...lines} />))}
            {u.spacing && <p className={s.note}>{t(hunks ? 'updates.spacing' : 'updates.onlySpacing')}</p>}
          </div>
        </div>
      </div>
      <Viewer files={viewing} onClose={() => setViewing(null)} />
    </section>
  );
}

// ------------------------------------------------------------------ what has to be known first
function Notices({ update: u, fetching, onAgain, onView }) {
  const t = useT();
  const fmt = useFormat();
  const { lost } = useFacts();
  const changed = useChanged();
  const { less, notes, favorites } = u.difference, back = !u.changed;      // back: to what it was before somebody changed it here
  // what would be gone for good, to be seen before it is
  const stays = new Set(u.rows.map((r) => r.after?.file?.id)), gone = less ? u.rows.filter((r) => r.kind === 'removed' && r.before.type === 'media' && !stays.has(r.before.file.id)).map((r) => r.before) : [];
  const pictures = gone.filter((l) => l.media === 'image' || l.file.poster);
  const attached = [notes && t('updates.notes', { n: fmt.number(notes) }), favorites && t('updates.favorites', { n: fmt.number(favorites) })].filter(Boolean).join(t('updates.and'));
  return (
    <>
      {less && (
        <section className={s.warning} role="alert">
          <Icon name="alert" size={24} />
          <div>
            <h4>{t('updates.less.title')}</h4>
            <p className={s.lost}>{lost(u.difference).join(' · ')}</p>
            {pictures.length > 0 && (
              <div className={s.gone}>
                {pictures.slice(0, 8).map((l) => <button key={l.file.id} type="button" aria-label={l.file.name} onClick={() => onView(l.file, null)}><Picture src={l.file.poster ?? l.file.url} /></button>)}
                {pictures.length > 8 && <span className="num">+{pictures.length - 8}</span>}
              </div>
            )}
            <p>{t(back ? 'updates.modified.back' : 'updates.less.why')}</p>
            {u.modified && <p>{back ? changed(u.modified) : t('updates.less.orYours')}</p>}
            <p>{t('updates.less.then')}</p>
            {attached && <p>{t('updates.attached', { what: attached })}</p>}
            {!back && <Button size="sm" icon="refresh" loading={fetching} disabled={fetching} onClick={onAgain}>{t('updates.again')}</Button>}
          </div>
        </section>
      )}
      {u.modified && !(less && back) && (
        <section className={s.notice}>
          <Icon name="edit" size={18} />
          <div>
            <h4>{t(back ? 'updates.modified.back' : 'updates.modified.title')}</h4>
            <p>{changed(u.modified)}</p>
          </div>
        </section>
      )}
      {attached && !less && <section className={s.notice}><Icon name="note" size={18} /><div><h4>{t('updates.attached', { what: attached })}</h4></div></section>}
    </>
  );
}

/** The whole post from its beginning to its end as a strip, with what changes in it. A press goes there. */
function Ribbon({ rows, onGo }) {
  const t = useT();
  const parts = useMemo(() => {
    const out = [];
    let hunk = -1, before = 'same';
    for (const row of rows) {
      const tone = TONE[row.kind] ?? 'same', size = Math.max(sizeOf(row.before), sizeOf(row.after));
      if (row.kind !== 'same' && before === 'same') hunk++;
      before = row.kind;
      if (out.at(-1)?.tone === tone) out.at(-1).size += size;
      else out.push({ tone, size, hunk });
    }
    return out;
  }, [rows]);
  return (
    <div className={s.ribbon} role="group" aria-label={t('updates.where')}>
      {parts.map(({ tone, size, hunk }, i) => (tone === 'same' ? <i key={i} style={{ flexGrow: size }} />
        : <button key={i} type="button" data-tone={tone} style={{ flexGrow: size }} aria-label={t(`updates.tones.${tone}`)} onClick={() => onGo(hunk)} />))}
    </div>
  );
}

/** Lines that are the same on both sides, like pages between two that are sewn together. */
function Fold({ rows, onOpen }) {
  const t = useT();
  const fmt = useFormat();
  const files = rows.filter((r) => r.after.type === 'media').length, lines = rows.length - files;
  const what = [lines && t('updates.unchangedLines', { n: fmt.number(lines) }), files && t('updates.unchangedFiles', { n: fmt.number(files) })].filter(Boolean).join(t('updates.and'));
  return <button type="button" className={s.fold} onClick={onOpen}><span><Icon name="expand" size={13} />{what}</span></button>;
}

// ------------------------------------------------------------------ what is not in the text
/** The title, and of the rest what has changed. */
function Fields({ update: u, ...lines }) {
  const t = useT();
  const lang = useLang();
  const fmt = useFormat();
  const { before, after } = u;
  const text = (value) => (value ? { type: 'text', text: value, runs: [{ text: value }] } : null);
  const field = (name, a, b, marks) => ({ name, row: { kind: !marks ? 'changed' : !a ? 'added' : !b ? 'removed' : 'changed', before: text(a), after: text(b), marks: a && b && marks ? marks : null } });
  const has = (name) => u.difference.fields.includes(name);
  const cover = (file) => file && { type: 'media', media: 'image', file: file.kind === 'image' ? file : { ...file, url: file.poster } };
  const label = (names) => names?.[lang] ?? names?.en ?? '';
  const rows = [
    u.title ? { title: true, ...field(t('updates.labels.title'), before.title, after.title, u.title) } : { title: true, name: t('updates.labels.title'), row: { kind: 'same', before: text(before.title), after: text(after.title) } },
    u.subtitle && field(t('updates.labels.subtitle'), before.subtitle, after.subtitle, u.subtitle),
    has('publishedAt') && field(t('updates.labels.publishedAt'), fmt.dateTime(before.publishedAt), fmt.dateTime(after.publishedAt)),
    has('coverId') && before.cover?.id !== after.cover?.id && { name: t('updates.labels.coverId'), row: { kind: !before.cover ? 'added' : !after.cover ? 'removed' : 'changed', before: cover(before.cover), after: cover(after.cover) } },
    ...u.keys.map((k) => field(label(k.labels), k.before && (label(k.before.labels) || k.before.value), k.after && (label(k.after.labels) || k.after.value))),
  ].filter(Boolean);
  return <div className={s.fields}>{rows.map(({ name, title, row }, i) => <div key={i} className={s.field} data-title={title}>{!(title && row.kind === 'same') && <span className={s.label}>{name}</span>}<Change row={row} {...lines} /></div>)}</div>;
}

// ------------------------------------------------------------------ one row
function Change({ row, hunk, split, view }) {
  const t = useT();
  const { kind, before, after, marks } = row;
  const line = (side, tone, content) => (
    <div className={s.line} data-side={side} data-tone={tone}>
      {SIGN[tone] && <span className={s.sign} role="img" aria-label={t(`updates.kinds.${tone}`)}>{SIGN[tone]}</span>}
      {content}
    </div>
  );
  const old = before && <Content line={before} marks={marks?.before} open={kind !== 'same' && (() => view(before.file, null))} />;
  const now = after && <Content line={after} marks={marks?.after} open={kind !== 'same' && (() => view(null, after.file))} />;
  const none = <div className={s.line} data-empty="" />;

  let content;
  if (kind === 'changed' && before?.type === 'media' && !row.renamed && before.media === 'image' && after.media === 'image') {
    content = (
      <div className={s.exchange}>
        {line('before', 'removed', <Content line={before} open={() => view(before.file, after.file)} />)}
        {line('after', 'added', <Content line={after} open={() => view(before.file, after.file)} />)}
        <Button size="sm" icon="cols-2" className={s.compare} onClick={() => view(before.file, after.file)}>{t('updates.compare')}</Button>
      </div>
    );
  } else if (kind === 'changed') content = <>{old ? line('before', 'removed', old) : split && none}{now ? line('after', 'added', now) : split && none}</>;
  else if (kind === 'same') content = split ? <>{line('before', null, old)}{line('after', null, now)}</> : line('after', null, now);
  else if (kind === 'format') content = split ? <>{line('before', null, old)}{line('after', 'format', now)}</> : line('after', 'format', now);
  else content = before ? <>{line('before', kind, old)}{split && none}</> : <>{split && none}{line('after', kind, now)}</>;
  return (
    <div className={s.change} data-hunk={hunk} data-kind={kind}>
      {content}
      {kind === 'format' && <span className={s.hint}>{t('updates.kinds.format')}</span>}
      {(kind === 'away' || kind === 'here') && <span className={s.hint}>{t(`updates.kinds.${kind}`)}</span>}
      {row.relinked && <span className={s.hint}>{t('updates.kinds.relinked')}</span>}
    </div>
  );
}

/** The runs of a line, divided where a marked part begins or ends. */
function pieces(runs, marks) {
  const out = [];
  let at = 0;
  for (const run of runs) {
    const end = at + run.text.length;
    for (let from = at; from < end;) {
      const mark = marks?.find(([, to]) => to > from), inside = !!mark && mark[0] <= from;
      const to = Math.min(end, !mark ? end : inside ? mark[1] : mark[0]);
      out.push({ run: { ...run, size: undefined, text: run.text.slice(from - at, to - at) }, marked: inside });
      from = to;
    }
    at = end;
  }
  return out;
}

/** What is on a line. marks: the parts of its text that differ · open(): look at its picture or video large */
function Content({ line, marks, open }) {
  const t = useT();
  const fmt = useFormat();
  switch (line.type) {
    case 'divider': return <hr className={s.divider} />;
    case 'card': {
      const { title, description, href } = line.card, name = title || line.target;
      return <span className={s.card}><Icon name="link-card" size={17} /><span><b>{name}</b>{description && <span>{description}</span>}{href && href !== name && <small>{href}</small>}</span></span>;
    }
    case 'media': {
      const { file } = line, looks = line.media === 'image' || line.media === 'video', name = file.name + (file.ext ? '.' + file.ext : '');
      const about = [file.width > 0 && `${file.width} × ${file.height}`, fmt.bytes(file.size)].filter(Boolean).join(' · ');
      const ratio = file.width > 0 ? file.width / file.height : 1.4;
      const picture = <><Picture src={line.media === 'video' ? file.poster : file.url} ratio={ratio} className={s.picture} style={{ '--ratio': ratio }} />{line.media === 'video' && <span className={s.play}><Icon name="play" size={18} /></span>}</>;
      if (looks) return (
        <span className={s.media}>
          {open ? <button type="button" className={s.shot} aria-label={`${t('multimedia.view')}: ${name}`} onClick={open}>{picture}</button> : <span className={s.shot}>{picture}</span>}
          <small className="num">{about}</small>
        </span>
      );
      return <span className={s.file}><b className="typed" style={{ '--tint': tintOf(file.ext) }}>{file.ext || '–'}</b><span>{name}</span><small className="num">{fmt.bytes(file.size)}</small></span>;
    }
    default: {
      const { level, code, caption, quote = 0, indent = 0, marker, runs } = line;
      return (
        <span className={s.text} data-level={level} data-code={code} data-caption={caption} data-quoted={quote > 0 || undefined} style={{ '--quote': quote, '--indent': indent }}>
          {marker && <span className={s.marker}>{marker}</span>}
          {pieces(runs, marks).map(({ run, marked }, i) => {
            const text = <Run run={run} />;
            const linked = run.href ? <a href={run.href} target="_blank" rel="noreferrer">{text}</a> : text;
            return marked ? <mark key={i}>{linked}</mark> : <Fragment key={i}>{linked}</Fragment>;
          })}
        </span>
      );
    }
  }
}
