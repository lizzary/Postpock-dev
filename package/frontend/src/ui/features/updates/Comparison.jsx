import { Fragment, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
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
import { divide, fold } from './stretches.js';
import { useFacts } from './updateHooks.js';
import s from './Comparison.module.css';

const AIR = 28;                  // px above what was gone to, for the line before it
const NEAR = 14;                 // px beside a block on the bar that still count as a press on it
const SIGN = { removed: '−', added: '+', away: '↗', here: '↘', format: '≈' };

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
  const scroller = useRef(null), bar = useRef(null), names = useRef(null), ring = useRef(null);
  const way = useRef({ goal: 0, until: 0 });             // where the page is being scrolled to, and until when it may be on its way there
  const [current, setCurrent] = useState(null);          // the change that was gone to last, by its number
  const [viewing, setViewing] = useState(null);          // { before, after }: files that are looked at large
  useEffect(() => { setCurrent(null); }, [u?.id]);
  const stretches = useMemo(() => divide(u?.rows ?? []), [u?.rows]);
  const view = useCallback((before, after) => setViewing({ before, after }), []);
  if (!u) return <section className={s.pane}>{error ? <div className={s.center}><Empty title={errorText(t, error)} action={<Button icon="refresh" onClick={refetch}>{t('common.retry')}</Button>} /></div> : <div className={s.center} role="status" aria-label={t('common.loading')}><Spinner size={22} /></div>}</section>;

  const changes = stretches.filter((x) => x.tone).length;
  const pieces = () => [...scroller.current.querySelectorAll('[data-piece]')];
  /** What can be read at the moment: between what sticks to the upper edge and the lower one. */
  const readable = () => ({ from: Math.max(...[bar, names].map((x) => x.current?.getBoundingClientRect().bottom ?? 0)), to: scroller.current.getBoundingClientRect().bottom });
  const show = (n) => {
    const box = scroller.current, piece = pieces()[n], { top, bottom } = piece.getBoundingClientRect(), { from, to } = readable(), now = performance.now();
    // what can be seen as a whole stays where it is, unless the page is just moving to another place
    if (now < way.current.until || top < from || bottom > to) {
      const sticks = bar.current.offsetHeight + (names.current?.offsetHeight ?? 0), goal = box.scrollTop + top - box.getBoundingClientRect().top - sticks - AIR;
      way.current = { goal: Math.max(0, Math.min(goal, box.scrollHeight - box.clientHeight)), until: now + 3000 };
      box.scrollTo({ top: way.current.goal, behavior: calm() ? 'auto' : 'smooth' });
    }
    ring.current?.cancel();                              // one at a time
    ring.current = pointOut(piece, small ? -3 : 3);
    setCurrent(n);
  };
  /** The page has come to rest. The time of the ring begins when its place is reached; anywhere else it was only the end of an earlier way. */
  const arrive = () => {
    if (performance.now() >= way.current.until || Math.abs(scroller.current.scrollTop - way.current.goal) > 2) return;
    ring.current.currentTime = 0;
    way.current.until = 0;
  };
  /** To the next change or the one before: seen from the one that was gone to last, be it in view or still on its way there, and otherwise from where somebody reads. */
  const go = (step) => {
    const at = pieces().map((piece) => piece.getBoundingClientRect()), last = at.length - 1, { from, to } = readable();
    const there = current !== null && (performance.now() < way.current.until || (at[current].bottom > from && at[current].top < to));
    const next = there ? current + step : step > 0 ? at.findIndex((r) => r.top >= from) : at.findLastIndex((r) => r.top < from);
    show(next >= 0 ? Math.min(next, last) : step > 0 ? last : 0);
  };
  const lines = { split: split && !small, view };
  return (
    <section className={s.pane} onKeyDown={(e) => { if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === 'n' || e.key === 'p') && changes) { e.preventDefault(); go(e.key === 'n' ? 1 : -1); } }}>
      <div ref={scroller} className={s.scroll} tabIndex={-1} data-autofocus="" onScrollEnd={arrive}>
        <header className={s.head}>
          <div className={s.headText}>
            <h3>{u.before.title}</h3>
            <p className={s.meta}>{t('updates.fetchedAt', { date: fmt.relative(u.fetchedAt) })} · {facts(u.difference).join(' · ')}</p>
          </div>
          {deciding && <div className={s.deciding}>{deciding}</div>}
        </header>
        <Notices update={u} fetching={fetching} onAgain={onAgain} onView={view} />
        <div ref={bar} className={s.tools}>
          <Ribbon stretches={stretches} current={current} onGo={show} />
          {changes > 1 && (
            <span className={s.nav}>
              <span className="num">{t('updates.changes', { n: changes })}</span>
              <IconButton icon="chevron-up" size="sm" label={`${t('updates.previous')} (P)`} onClick={() => go(-1)} />
              <IconButton icon="chevron-down" size="sm" label={`${t('updates.next')} (N)`} onClick={() => go(1)} />
            </span>
          )}
          {onSplit && <Segmented size="sm" label={t('updates.layout')} value={split ? 'split' : 'one'} onChange={(v) => onSplit(v === 'split')} options={[{ value: 'one', label: t('updates.unified') }, { value: 'split', label: t('updates.split') }]} />}
        </div>
        <div className={s.post} lang={u.after.lang || undefined} data-split={lines.split}>
          {lines.split && <div ref={names} className={s.sides}><span>{t('updates.current')}</span><span>{t('updates.proposed')}</span></div>}
          <Fields update={u} {...lines} />
          {/* of another version nothing is unfolded yet */}
          <Text key={u.id} stretches={stretches} spacing={u.spacing} {...lines} />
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

/**
 * The whole post from its beginning to its end as a thread, and on it what changes: each block is one piece of the text, and a
 * press goes there. current: the one that was gone to last
 */
function Ribbon({ stretches, current, onGo }) {
  const t = useT();
  const press = (e) => {
    const blocks = [...e.currentTarget.querySelectorAll('button')], own = blocks.indexOf(e.target.closest('button'));
    if (own >= 0) { onGo(own); return; }
    // where there are many they are narrow, and a press beside one is meant for it
    const away = blocks.map((el) => { const r = el.getBoundingClientRect(); return Math.max(r.left - e.clientX, e.clientX - r.right); }), least = Math.min(...away);
    if (least <= NEAR) onGo(away.indexOf(least));
  };
  let n = -1;
  return (
    <div className={s.ribbon} role="group" aria-label={t('updates.where')} style={{ '--parts': stretches.length }} onClick={press}>
      {stretches.map(({ tone, size }, i) => (tone ? <button key={i} type="button" data-tone={tone} aria-current={++n === current || undefined} aria-label={t(`updates.tones.${tone}`)} style={{ flexGrow: size }} /> : <i key={i} style={{ flexGrow: size }} />))}
    </div>
  );
}

/** The text, piece by piece. It can be very long, and is not drawn anew for every step that is made on the bar. */
const Text = memo(function Text({ stretches, spacing, ...lines }) {
  const t = useT();
  return (
    <div>
      {stretches.map(({ tone, rows }, i) => (tone
        ? <div key={i} className={s.piece} data-piece="" data-tone={tone}>{rows.map((row, k) => <Change key={k} row={row} {...lines} />)}</div>
        : <Unchanged key={i} rows={rows} first={!i} last={i === stretches.length - 1} {...lines} />))}
      {spacing && <p className={s.note}>{t(stretches.some((x) => x.tone) ? 'updates.spacing' : 'updates.onlySpacing')}</p>}
    </div>
  );
});

/** Lines that are the same on both sides. Those with no change beside them are folded away, until somebody wants to see them. */
function Unchanged({ rows, first, last, ...lines }) {
  const [open, setOpen] = useState(false);
  const [before, folded, after] = open ? [rows, [], []] : fold(rows, first, last);
  const row = (x, i) => <Change key={i} row={x} {...lines} />;
  return <>{before.map(row)}{folded.length > 0 && <Fold rows={folded} onOpen={() => setOpen(true)} />}{after.map(row)}</>;
}

/** The seam where they are, like that of pages which are sewn together. */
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
function Change({ row, split, view }) {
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
    <div className={s.change} data-kind={kind}>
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
