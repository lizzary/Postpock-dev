import { useCallback, useDeferredValue, useEffect, useMemo, useRef, useState } from 'react';
import { indexActions, useIndexing, useIndexMap, useIsIndexing, usePlatforms } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Chip } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { Empty, Spinner, toast } from '../../components/feedback.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { AuthorGroup } from './AuthorGroup.jsx';
import { STATES, countUp, idsOf, isLacking, partsOf } from './parts.js';
import s from './PostsPane.module.css';

const NOTHING = new Set();

/**
 * Every post and file with the status of its index, and choosing which to index. Choosing a post chooses the files in
 * it that can be indexed too; each of them can be left out again. Like the sync checklist it works at every level:
 * author ticks, shift-click, press-and-drag, and dragging along an author's timeline.
 */
export function PostsPane({ hidden, start, onModels }) {
  const t = useT();
  const fmt = useFormat();
  const { ready } = useIndexing();
  const indexing = useIsIndexing();
  const { data: platforms } = usePlatforms();
  const { data: map, loading } = useIndexMap();
  const [filter, setFilter] = useState(start.filter ?? 'all');
  const [query, setQuery] = useState('');
  const [focus, setFocus] = useState(start.authorId ? [start.authorId] : []);
  const [opened, setOpened] = useState(() => new Set());
  const [folded, setFolded] = useState(() => new Set());        // closed by hand while a short list shows all of itself
  const [picked, setPicked] = useState(() => new Map());        // author id → the parts chosen of their posts
  const [choosing, setChoosing] = useState(false);
  const [sending, setSending] = useState(false);
  const focusBtn = useRef(null);
  const list = useRef(null);

  const scope = useMemo(() => (map ?? []).filter((a) => !focus.length || focus.includes(a.id)), [map, focus]);
  const counts = useMemo(() => countUp(scope), [scope]);
  const q = useDeferredValue(query.trim().toLowerCase());
  const groups = useMemo(() => scope.map((author) => ({
    author, shown: filter === 'all' && !q ? author.posts : author.posts.filter((p) => (filter === 'all' || p.state === filter) && (!q || p.title.toLowerCase().includes(q))),
  })).filter((g) => g.shown.length), [scope, filter, q]);
  const short = (q || focus.length > 0 || filter !== 'all') && groups.length <= 4;
  const isOpen = (id) => (short ? !folded.has(id) : opened.has(id));
  useEffect(() => setFolded(new Set()), [filter, q, focus]);
  const allOpen = groups.length > 0 && groups.every((g) => isOpen(g.author.id));

  // ---------------------------------------------------------------- choosing
  const where = useMemo(() => new Map((map ?? []).flatMap((a) => a.posts.map((p) => [p.id, [a.id, p]]))), [map]);
  const wherePost = useRef(where);
  wherePost.current = where;
  const setParts = useCallback((authorId, ids, on) => setPicked((cur) => {
    const own = new Set(cur.get(authorId));
    for (const id of ids) (on ? own.add(id) : own.delete(id));
    return new Map(cur).set(authorId, own);
  }), []);
  const setPosts = useCallback((postIds, on) => {
    const byAuthor = new Map();
    for (const id of postIds) { const at = wherePost.current.get(id); if (at) byAuthor.set(at[0], [...(byAuthor.get(at[0]) ?? []), ...idsOf(at[1])]); }
    for (const [authorId, ids] of byAuthor) setParts(authorId, ids, on);
  }, [setParts]);
  const wholeOn = (id) => { const at = where.get(id); return !!at && idsOf(at[1]).every((x) => picked.get(at[0])?.has(x)); };
  const row = useRowPicking({ order: groups.filter((g) => isOpen(g.author.id)).flatMap((g) => g.shown.map((p) => p.id)), isOn: wholeOn, set: setPosts });
  const flip = useRef(null);
  flip.current = short ? setFolded : setOpened;
  const toggleOpen = useCallback((id) => flip.current((cur) => { const n = new Set(cur); if (!n.delete(id)) n.add(id); return n; }), []);
  /** Everything in the listed posts that a working model could index now: no index yet, or an old one (or a failed one, when those are listed). */
  const pending = useMemo(() => new Map(groups.map(({ author, shown }) => [author.id, new Set(shown.flatMap((p) => partsOf(p)
    .filter((x) => ready[x.kind] && (isLacking(x) || (filter === 'failed' && x.status === 'failed'))).map((x) => x.id)))]).filter(([, ids]) => ids.size)), [groups, filter, ready.text, ready.image]); // eslint-disable-line react-hooks/exhaustive-deps

  // arriving from a post, or from a reminder: what lacks an index is already chosen
  const begun = useRef(false);
  useEffect(() => {
    if (!map || loading || begun.current) return;            // not by what was known the last time the page was open
    begun.current = true;
    if (start.postId) {
      const [authorId, post] = where.get(start.postId) ?? [];
      if (post) setParts(authorId, partsOf(post).filter(isLacking).map((x) => x.id), true);
      requestAnimationFrame(() => list.current?.querySelector(`[data-post="${start.postId}"]`)?.scrollIntoView({ block: 'center' }));
    } else if (start.pick) setPicked(pending);
  }, [map, loading]); // eslint-disable-line react-hooks/exhaustive-deps

  const chosen = useMemo(() => {
    const out = { posts: 0, files: 0, todo: [], done: [], without: { text: 0, image: 0 } };
    for (const [id, own] of picked) {
      if (!own.size) continue;
      for (const p of map?.find((a) => a.id === id)?.posts ?? []) for (const x of partsOf(p)) {
        if (!own.has(x.id)) continue;
        if (x.id === p.id) out.posts++; else out.files++;
        if (x.status === 'queued') continue;
        if (!ready[x.kind]) out.without[x.kind]++; else (x.status === 'indexed' ? out.done : out.todo).push(x.id);
      }
    }
    return out;
  }, [picked, map, ready.text, ready.image]); // eslint-disable-line react-hooks/exhaustive-deps
  const again = !chosen.todo.length && chosen.done.length > 0;
  const ids = again ? chosen.done : chosen.todo;

  const run = async () => {
    setSending(true);
    const res = await indexActions.submit(ids, { again });
    setSending(false);
    if (!res.accepted) { toast(t('indexing.nothingToDo'), { tone: 'warn' }); return; }
    toast(t('indexing.started', { n: fmt.number(res.accepted) }), { tone: 'ok', icon: 'index' });
    setPicked(new Map());
    if (filter !== 'all') setFilter('queued');         // what was listed is on its way now: follow it there
  };
  // …until nothing is left there (the list hears of a change a moment after the task does)
  useEffect(() => {
    if (filter !== 'queued' || !map || counts.queued || indexing) return undefined;
    const id = setTimeout(() => setFilter('all'), 900);
    return () => clearTimeout(id);
  }, [filter, map, counts.queued, indexing]);

  if (!map) return <section className={s.pane} hidden={hidden}><div className={s.wait}><Spinner size={20} /></div></section>;
  if (!map.length) return <section className={s.pane} hidden={hidden}><div className={s.wait}><Empty title={t('author.emptyTitle')} /></div></section>;
  const focusLabel = !focus.length ? t('picker.allAuthors') : focus.length === 1 ? scope[0]?.name : t('picker.authorsCount', { n: focus.length });
  const pendingCount = [...pending.values()].reduce((n, x) => n + x.size, 0);
  const anyPicked = chosen.posts + chosen.files > 0;

  return (
    <section className={s.pane} hidden={hidden}>
      <div className={s.top}>
        {!ready.text && (
          <p className={s.notice}><Icon name="alert" size={16} /><span>{t('indexing.needsTextModel')}</span><button type="button" onClick={onModels}>{t('indexing.chooseModel')}</button></p>
        )}
        <div className={s.coverage}>
          {['posts', 'images', 'documents'].map((k) => <Coverage key={k} kind={k} of={counts.coverage[k]} noModel={k === 'images' && !ready.image} onModels={onModels} />)}
        </div>
        <div className={s.filters}>
          {['all', ...STATES].map((st) => (st === 'all' || counts[st] > 0 || filter === st) && (
            <Chip key={st} selected={filter === st} onClick={() => setFilter(st)} count={fmt.number(counts[st])}>
              {st !== 'all' && <i className={s.legend} data-state={st} />}{t(`indexing.states.${st}`)}
            </Chip>
          ))}
        </div>
        <div className={s.tools}>
          <button ref={focusBtn} type="button" className={s.focusBtn} data-on={focus.length > 0} onClick={() => setChoosing((v) => !v)} aria-expanded={choosing}>
            <Icon name="user" size={14} /><span>{focusLabel}</span><Icon name="chevron-down" size={13} />
          </button>
          {focus.length > 0 && <button type="button" className={s.textBtn} onClick={() => setFocus([])}>{t('common.clear')}</button>}
          <label className={s.search}>
            <Icon name="search" size={14} />
            <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('sync.filter')} spellCheck={false} />
            {query && <button type="button" onClick={() => setQuery('')} aria-label={t('common.clear')}><Icon name="close" size={12} /></button>}
          </label>
          <button type="button" className={s.textBtn} disabled={!groups.length}
            onClick={() => flip.current(new Set(allOpen === short ? groups.map((g) => g.author.id) : []))}>
            <Icon name={allOpen ? 'chevron-up' : 'chevron-down'} size={13} />{allOpen ? t('sync.collapseAll') : t('sync.expandAll')}
          </button>
        </div>
      </div>
      <Popover open={choosing} onClose={() => setChoosing(false)} anchor={focusBtn} placement="bottom-end" trapFocus={false} label={t('picker.authors')}>
        <AuthorSelector authors={map.map((a) => ({ ...a, postCount: a.posts.length }))} platforms={platforms ?? []} value={focus} onChange={setFocus} autoFocus />
      </Popover>

      <div ref={list} className={s.list}>
        {!groups.length && <div className={s.none}><Icon name={filter === 'none' ? 'check-circle' : 'search'} size={20} />{t(filter === 'none' && !q ? 'indexing.rail.allIndexed' : 'sync.noneInFilter')}</div>}
        {groups.map((g) => (
          <AuthorGroup key={g.author.id} author={g.author} shown={g.shown} picked={picked.get(g.author.id) ?? NOTHING} open={isOpen(g.author.id)}
            startPost={start.postId} list={list} onToggle={toggleOpen} setPosts={setPosts} setParts={setParts} row={row} />
        ))}
      </div>

      <footer className={s.actions} data-active={anyPicked}>
        <div className={s.chosen}>
          <span className={`${s.count} num`} role="status">
            {anyPicked ? t('indexing.chosen', { posts: t('indexing.nPosts', { n: fmt.number(chosen.posts) }), files: t('indexing.nFiles', { n: fmt.number(chosen.files) }) }) : t('indexing.chosenNone')}
          </span>
          {!anyPicked && pendingCount > 0 && <Button variant="ghost" size="sm" onClick={() => setPicked(pending)}>{t('indexing.pickPending')}</Button>}
          {anyPicked && <Button variant="quiet" size="sm" onClick={() => setPicked(new Map())}>{t('common.clear')}</Button>}
        </div>
        {chosen.without.image > 0 && (
          <span className={`${s.without} num`}><Icon name="alert" size={14} /><span>{t('indexing.withoutModel', { n: fmt.number(chosen.without.image) })}</span><button type="button" onClick={onModels}>{t('indexing.chooseModel')}</button></span>
        )}
        {!again && chosen.done.length > 0 && <span className={`${s.skip} num`}>{t('indexing.upToDate', { n: fmt.number(chosen.done.length) })}</span>}
        <Button variant="primary" icon="index" disabled={!ids.length} loading={sending} onClick={run}>
          {t(again ? 'indexing.runAgain' : 'indexing.run', { n: fmt.number(ids.length) })}
        </Button>
      </footer>
    </section>
  );
}

function Coverage({ kind, of, noModel, onModels }) {
  const t = useT();
  const fmt = useFormat();
  const w = (n) => ({ width: `${of.total ? (n / of.total) * 100 : 0}%` });
  return (
    <div className={s.cover}>
      <div className={s.coverHead}>
        <span className={s.coverName}>{t(`indexing.kinds.${kind}`)}</span>
        {noModel && of.total > 0 && <button type="button" className={s.noModel} onClick={onModels} title={t('indexing.noModel')}><Icon name="alert" size={13} /><span>{t('indexing.noModel')}</span></button>}
        <span className={`${s.coverCount} num`}><b>{fmt.number(of.indexed)}</b> / {fmt.number(of.total)}</span>
      </div>
      <div className={s.bar} role="img" aria-label={t('indexing.coverage', { kind: t(`indexing.kinds.${kind}`), n: fmt.number(of.indexed), total: fmt.number(of.total) })}>
        {['indexed', 'stale', 'failed', 'queued'].map((k) => <span key={k} data-state={k} style={w(of[k])} />)}
      </div>
    </div>
  );
}
