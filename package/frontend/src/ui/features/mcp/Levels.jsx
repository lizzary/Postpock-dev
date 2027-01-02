import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { mcpKey } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Tick } from '../../components/controls.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { Avatar } from '../../components/media.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import s from './Levels.module.css';

const { PERMISSIONS, chooseAuthors, choosePlatforms, grant, holds, isBlind, placeOf, placesOf, reached } = mcpKey;
const ICON = { platform: 'layers', author: 'users', post: 'page' };
const SHOWN = 6;                     // platforms on a phone, before the others are asked for

/**
 * The three levels of a key, from wide to narrow. What is chosen on one of them decides what there is on the next, and an author
 * brings the platform along. draft: { scope, permissions } · onChange({ scope } or { permissions }) · watch(ids): these strands
 * are pointed at, or null (see Streams)
 */
export function Levels({ draft, onChange, directory, watch }) {
  const inside = useMemo(() => reached(draft.scope, directory.authors), [draft.scope, directory]);
  const [reveal, setReveal] = useState(null);      // platforms whose authors should be in view, see AuthorSelector
  const [came, setCame] = useState(null);          // { ids, n }: platforms that have just come along with an author
  const shared = {
    draft, directory, inside, watch,
    onScope: (scope) => onChange({ scope }), onPermissions: (permissions) => onChange({ permissions }),
  };
  return (
    <div className={s.levels}>
      <PlatformLevel {...shared} came={came} onChosen={(ids) => setReveal((cur) => ({ ids, n: (cur?.n ?? 0) + 1 }))} />
      <AuthorLevel {...shared} reveal={reveal} onCame={(ids) => setCame((cur) => ({ ids, n: (cur?.n ?? 0) + 1 }))} />
      <PostLevel {...shared} />
    </div>
  );
}

// ------------------------------------------------------------------ what they have in common
function Head({ level, children }) {
  const t = useT();
  return <h3 className={s.title}><Icon name={ICON[level]} size={16} />{t(`mcp.levels.${level}`)}{children}</h3>;
}

const Box = () => <span className={s.box}><Icon name="check" size={11} stroke={2.4} /></span>;
/** What may be done on a level, each with a press. Deleting reads as the weightier choice. */
function Actions({ level, draft: { permissions }, onPermissions }) {
  const t = useT();
  return (
    <div>
      <div className={s.chips} role="group" aria-label={t('mcp.permissions')}>
        {PERMISSIONS[level].map((p) => (
          <Tooltip key={p} label={t(`mcp.tips.${level}.${p}`)}>
            <button type="button" className={s.chip} aria-pressed={!!permissions[level][p]} data-heavy={p === 'delete'} onClick={() => onPermissions(grant(permissions, level, p, !permissions[level][p]))}>
              <Box />{t(`mcp.perms.${level}.${p}`)}
            </button>
          </Tooltip>
        ))}
      </div>
      {isBlind(permissions, level) && <Warning>{t(`mcp.notes.blind.${level}`)}</Warning>}
    </div>
  );
}
const Warning = ({ children }) => <p className={s.warning}><Icon name="alert" size={14} />{children}</p>;

/** The line over what there is to choose from: how many are, and all or none of them at once. */
function ScopeLine({ n, total, onAll }) {
  const t = useT(), all = n === total;
  return (
    <div className={s.scopeLine}>
      <span>{t('mcp.scope')}</span>
      <span className={`${s.amount} num`}><b>{n}</b> / {total}</span>
      <button type="button" disabled={!total} onClick={() => onAll(!all)}>{t(all && total ? 'common.selectNone' : 'common.selectAll')}</button>
    </div>
  );
}
// ------------------------------------------------------------------ platforms
function PlatformLevel({ draft, directory, inside, watch, came, onChosen, onScope, onPermissions }) {
  const t = useT(), narrow = useNarrow();
  const { platforms, authors } = directory, { scope, permissions } = draft;
  const [whole, setWhole] = useState(false);
  const count = (list) => { const by = new Map(); for (const a of list) by.set(a.platformId, (by.get(a.platformId) ?? 0) + 1); return by; };
  const there = useMemo(() => count(authors), [authors]), chosen = useMemo(() => count(inside), [inside]);
  const states = platforms.map((p) => holds(scope, p)), on = states.filter((x) => x !== 'off').length;
  const turn = (list, yes) => { onScope(choosePlatforms(scope, list, yes, directory)); if (yes && list.length === 1) onChosen(list.map((p) => p.id)); };
  const strandsOn = (p) => { const own = authors.filter((a) => a.platformId === p.id).map((a) => a.id); return own.length ? own : [p.id]; };
  const fold = narrow && !whole && platforms.length > SHOWN + 1;
  // the ones in the scope are never folded away
  const shown = fold ? platforms.filter((p, i) => i < SHOWN || states[i] !== 'off') : platforms;
  return (
    <section className={s.level} data-level="platform" onPointerLeave={() => watch(null)}>
      <Head level="platform" />
      <Actions level="platform" draft={draft} onPermissions={onPermissions} />
      <ScopeLine n={on} total={platforms.length} onAll={(yes) => turn(platforms, yes)} />
      <ul className={s.list}>
        {shown.map((p) => {
          const state = holds(scope, p), total = there.get(p.id) ?? 0;
          return (
            <li key={p.id}>
              <button type="button" role="checkbox" aria-checked={state === 'mixed' ? 'mixed' : state === 'on'} aria-label={p.name} className={s.platform} data-on={state !== 'off'} data-platform={p.id}
                onClick={() => turn([p], state !== 'on')} onPointerEnter={(e) => e.pointerType === 'mouse' && watch(strandsOn(p))} onPointerLeave={() => watch(null)}>
                <Tick state={state} size={16} />
                <PlatformMark platform={p} size={22} />
                <span className={s.name}>{p.name}</span>
                {/* only in some of the databases: in which */}
                {state === 'mixed' && <span className={s.only}>{p.sources.filter((_, i) => scope.platforms.has(placesOf(p)[i])).map((x) => <DatabaseMark key={x.databaseId} id={x.databaseId} size={13} />)}</span>}
                <span className={`${s.of} num`}>{state !== 'off' && total > 0 && <><b>{chosen.get(p.id) ?? 0}</b> / </>}{total}</span>
                {came?.ids.includes(p.id) && <i key={came.n} className={s.came} />}
              </button>
            </li>
          );
        })}
        {shown.length < platforms.length && <li><button type="button" className={s.more} onClick={() => setWhole(true)}>{t('common.more')}<span className="num">{platforms.length - shown.length}</span><Icon name="chevron-down" size={14} /></button></li>}
        {!on && authors.length > 0 && <li className={s.note}>{t(narrow ? 'mcp.notes.pickNarrow' : 'mcp.notes.pick')}</li>}
        {permissions.platform.create && <li className={s.note}>{t('mcp.notes.createsPlatforms')}</li>}
      </ul>
    </section>
  );
}

// ------------------------------------------------------------------ authors
function AuthorLevel({ draft, directory, inside, watch, reveal, onCame, onScope, onPermissions }) {
  const t = useT(), narrow = useNarrow();
  const { platforms, authors } = directory, { scope, permissions } = draft;
  const box = useRef(null), field = useRef(null);
  const [open, setOpen] = useState(false);
  const pool = useMemo(() => authors.filter((a) => scope.platforms.has(placeOf(a))), [authors, scope]), ids = useMemo(() => inside.map((a) => a.id), [inside]);
  // the authors of a platform that has just been chosen come into view
  useEffect(() => {
    if (!reveal) return undefined;
    const id = requestAnimationFrame(() => {
      const head = box.current?.querySelector(`[data-section="${CSS.escape(reveal.ids[0])}"]`), list = head?.parentElement.parentElement;
      list?.scrollTo({ top: head.parentElement.offsetTop - list.offsetTop, behavior: 'smooth' });
    });
    return () => cancelAnimationFrame(id);
  }, [reveal]);

  const change = (next) => {
    const had = new Set(ids), now = new Set(next);
    const gone = authors.filter((a) => had.has(a.id) && !now.has(a.id)), added = authors.filter((a) => now.has(a.id) && !had.has(a.id));
    let result = scope;
    if (gone.length) result = chooseAuthors(result, gone, false, directory);
    if (added.length) result = chooseAuthors(result, added, true, directory);
    const along = platforms.filter((p) => holds(scope, p) === 'off' && holds(result, p) !== 'off');
    if (along.length) onCame(along.map((p) => p.id));
    onScope(result);
  };
  const everybody = authors.length > 0 && inside.length === authors.length;
  const notes = [permissions.author.create && 'createsAuthors', everybody && 'later'].filter(Boolean).map((key) => <p key={key}>{t(`mcp.notes.${key}`)}</p>);
  const under = notes.length > 0 && <div className={s.under}>{notes}</div>;
  const picker = (layout) => (
    <AuthorSelector layout={layout} className={s.picker} authors={authors} platforms={platforms} value={ids} onChange={change} reveal={reveal} foot={layout === 'stacked' ? under || null : undefined}
      platformProps={(p) => ({ 'data-section': p.id, 'data-out': holds(scope, p) === 'off' })} platformAside={(p) => holds(scope, p) === 'off' && <span className={s.outside}>{t('mcp.outside')}</span>}
      authorProps={(a) => ({ onPointerEnter: (e) => e.pointerType === 'mouse' && watch([a.id]), onPointerLeave: () => watch(null) })} />
  );
  return (
    <section ref={box} className={s.level} data-level="author" onPointerLeave={() => watch(null)}>
      <Head level="author" />
      <Actions level="author" draft={draft} onPermissions={onPermissions} />
      <ScopeLine n={inside.length} total={pool.length} onAll={(yes) => change(yes ? pool.map((a) => a.id) : [])} />
      {!narrow ? (authors.length ? picker('stacked') : <div className={s.note}><p>{t('mcp.noAuthors')}</p>{notes}</div>) : (
        <>
          <button ref={field} type="button" className={s.field} data-empty={!inside.length} disabled={!authors.length} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(true)}>
            {inside.length > 0 && <span className={s.faces}>{inside.slice(0, 4).map((a) => <Avatar key={a.id} src={a.avatar} name={a.name} size={28} />)}</span>}
            <span className={s.names}>{inside.length ? inside.slice(0, 3).map((a) => a.name).join(t('common.and')) + (inside.length > 3 ? ` +${inside.length - 3}` : '') : t(authors.length ? 'mcp.pickAuthors' : 'mcp.noAuthors')}</span>
            <Icon name="chevron-right" size={16} />
          </button>
          {under}
          <Popover open={open} onClose={() => setOpen(false)} anchor={field} label={t('mcp.pickAuthors')}>{picker()}</Popover>
        </>
      )}
    </section>
  );
}

// ------------------------------------------------------------------ posts
/** There is nothing to choose from: the posts come with their authors. What may be done with them says what it means. */
function PostLevel({ draft: { permissions }, inside, onPermissions }) {
  const t = useT(), fmt = useFormat(), id = useId();
  const posts = inside.reduce((n, a) => n + (a.postCount ?? 0), 0);
  const row = (level, p) => {
    const on = !!(level ? permissions[level][p] : permissions.export), name = level ? `${level}.${p}` : 'export';
    return (
      <li key={name}>
        <button type="button" role="checkbox" aria-checked={on} aria-label={t(`mcp.perms.${name}`)} aria-describedby={id + name} className={s.row} data-heavy={p === 'delete'} onClick={() => onPermissions(grant(permissions, level, p, !on))}>
          <Box />
          <span className={s.words}><span>{t(`mcp.perms.${name}`)}</span><span id={id + name} className={s.tip}>{t(`mcp.tips.${name}`)}</span></span>
        </button>
      </li>
    );
  };
  return (
    <section className={s.level} data-level="post">
      <Head level="post" />
      <p className={s.scopeLine}><span>{t('mcp.postScope')}</span><span className={`${s.amount} num`}>{t('mcp.posts', { n: fmt.number(posts) })}</span></p>
      <ul className={s.rows}>{PERMISSIONS.post.map((p) => row('post', p))}</ul>
      <ul className={`${s.rows} ${s.apart}`}>{row(null, null)}</ul>
      {isBlind(permissions, 'post') && <Warning>{t('mcp.notes.blind.post')}</Warning>}
      {permissions.export && !permissions.post.view && <Warning>{t('mcp.notes.onlyFiles')}</Warning>}
    </section>
  );
}
