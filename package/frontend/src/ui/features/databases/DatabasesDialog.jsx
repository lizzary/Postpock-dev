import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { storageActions, useDatabaseContents, useDatabases, useSettings, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useGlide } from '../../lib/useGlide.js';
import { useKept } from '../../lib/useKept.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Painted } from '../../art/land/Painted.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Spinner, toast, undoToast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import { Books, NoBooks, Shelf, authorsIn } from './Books.jsx';
import { CopySettingsDialog, PromoteDialog, UnmountDialog } from './DatabaseDialogs.jsx';
import { useTrade } from './useTrade.js';
import { useReasons } from './words.js';
import s from './DatabasesDialog.module.css';

/** The attached ones are listed in the order they were made, which stays the same when they come and go. */
const byAge = (a, b) => (a.id < b.id ? -1 : 1);

/**
 * The databases that are open, each a set of books. The primary one, whose settings and accounts apply to all, lies on the desk of a room full of books,
 * at night. Beside it, on shelves, are those that are attached to it: here they are added and unmounted, and one of them can take its place.
 */
export default function DatabasesDialog({ open, onClose }) {
  const t = useT();
  const why = useReasons();
  const { list, primary, several } = useDatabases();
  const { defaultDbPath } = useSettings();
  const { data, loading } = useDatabaseContents(open), contents = useKept(data, !open);      // they stay while the window closes
  const tasks = useTasks();
  const [busy, setBusy] = useState(null);                 // what is being done: 'add' | 'open' | the ID of a database
  const [problem, setProblem] = useState(null);           // { at: like busy, path, text }: why that could not be done
  const [picking, setPicking] = useState(null);           // the folder that is looked for: 'mount' | 'database'
  const [asking, setAsking] = useState(null);             // { what: 'promote' | 'unmount' | 'copy', database, tasks }
  const attached = useMemo(() => list.filter((d) => !d.primary).sort(byAge), [list]);
  const ids = attached.map((d) => d.id).join();
  const authorsOf = (d) => authorsIn({ data: contents, loading }, d);
  const layout = useRef(null), rows = useRef(null);
  const remember = useTrade(layout, primary?.id), holdPlaces = useGlide(rows, 'li', ids);
  // the button that was pressed goes with its row: the keyboard stays in the window
  useEffect(() => { if (open && document.activeElement === document.body) layout.current?.focus({ preventScroll: true }); }, [ids]); // eslint-disable-line react-hooks/exhaustive-deps

  const run = async (at, path, action) => {
    setBusy(at);
    setProblem(null);
    const { ok, error } = await action();
    setBusy(null);
    if (!ok) setProblem({ at, path, text: why.refusal(error) });
    return ok;
  };
  const mount = (at, path, found) => { holdPlaces(); return run(at, path, () => storageActions.mount(path, { create: found && !found.database })); };
  const unmount = async (database) => {
    holdPlaces();
    if (!await run(database.id, database.path, () => storageActions.unmount(database.id)) || !database.available) return;
    // by then the window may be closed: that it could not be taken back is told where the message was
    const takeBack = async () => { const { ok, error } = await storageActions.mount(database.path); if (!ok) toast(why.refusal(error), { tone: 'warn' }); };
    undoToast(t('databases.unmounted', { name: database.name }), { icon: 'database', label: t('common.undo'), onUndo: takeBack });
  };
  // What is at work there would be stopped, and what cannot be opened cannot be added again either: those are asked about
  const wantUnmount = (database) => {
    const at = tasks.filter((x) => (x.state === 'running' || x.state === 'queued') && x.databases.includes(database.id)).length;
    if (at || !database.available) setAsking({ what: 'unmount', database, tasks: at }); else unmount(database);
  };
  const openInstead = async (path) => {
    if (await run('open', path, () => storageActions.open(path))) toast(t('databases.switched'), { tone: 'ok', icon: 'database' });
  };
  const shelved = useNarrow() ? 62 : 78;                  // px: how long a tall volume is on a shelf, see .row
  const asked = (what) => (asking?.what === what ? asking.database : null), done = () => setAsking(null);
  const add = () => setPicking('mount'), elsewhere = !!defaultDbPath && !list.some((d) => d.path.toLowerCase() === defaultDbPath.toLowerCase());

  return (
    <Dialog open={open} onClose={onClose} bare label={t('databases.title')} className={s.dialog}>
      <div ref={layout} className={s.layout} tabIndex={-1}>
        {primary && (
          <Stage database={primary} named={several} content={contents?.get(primary.id)} authors={authorsOf(primary)}>
            {problem?.at === 'open' && <Problem {...problem} />}
            <div className={s.others}>
              <Button tone="art" size="sm" icon="folder-open" loading={busy === 'open'} disabled={!!busy} onClick={() => setPicking('database')}>{t('databases.openOther')}</Button>
              {elsewhere && <Button tone="art" size="sm" icon="undo" disabled={!!busy} onClick={() => openInstead(defaultDbPath)}>{t('databases.openDefault')}</Button>}
            </div>
          </Stage>
        )}
        <section className={s.paper}>
          {several ? (
            <>
              <h3 className={s.heading}>{t('databases.attached')}</h3>
              <p className={s.about}>{t('databases.about')}</p>
              <ul ref={rows} className={s.rows}>
                {attached.map((d, i) => (
                  <Row key={d.id || d.path} database={d} order={i} size={shelved} content={contents?.get(d.id)} authors={authorsOf(d)} busy={busy} problem={problem?.at === d.id ? problem : null}
                    onRetry={() => mount(d.id, d.path)} onPromote={() => setAsking({ what: 'promote', database: d })} onUnmount={() => wantUnmount(d)} />
                ))}
                <li style={{ '--i': attached.length }}>
                  <button type="button" className={`${s.row} ${s.add}`} disabled={!!busy} aria-label={t('databases.add')} onClick={add}>
                    <NoBooks size={shelved} />
                    <span className={s.hint}>{t(busy === 'add' ? 'databases.adding' : 'databases.addHint')}</span>
                    <span className={s.plus}>{busy === 'add' ? <Spinner size={15} /> : <Icon name="plus" size={16} />}{t('databases.add')}</span>
                  </button>
                  {problem?.at === 'add' && <Problem {...problem} />}
                </li>
              </ul>
              {attached.some((d) => d.available) && <Button variant="quiet" size="sm" icon="sliders" className={s.copy} disabled={!!busy} onClick={() => setAsking({ what: 'copy' })}>{t('databases.copy.title')}</Button>}
            </>
          ) : (
            <div className={s.first}>
              <span className={s.empty}><NoBooks size={112} count={5} /></span>
              <h3>{t('databases.firstTitle')}</h3>
              <p>{t('databases.firstBody')}</p>
              <Button variant="primary" size="lg" icon="plus" loading={busy === 'add'} disabled={!!busy} onClick={add}>{t(busy === 'add' ? 'databases.adding' : 'databases.add')}</Button>
              {problem?.at === 'add' && <Problem {...problem} />}
            </div>
          )}
        </section>
        <IconButton icon="close" label={t('common.close')} className={s.close} onClick={onClose} />
      </div>
      <FolderPicker open={!!picking} onClose={() => setPicking(null)} kind={picking ?? 'mount'} initialPath={picking === 'database' ? primary?.path : undefined}
        onPick={(path, found) => (picking === 'mount' ? mount('add', path, found) : openInstead(path))} />
      <PromoteDialog database={asked('promote')} from={primary} onStart={remember} onClose={done} />
      <UnmountDialog database={asked('unmount')} tasks={asking?.tasks} onClose={done} onConfirm={(d) => { done(); unmount(d); }} />
      <CopySettingsDialog open={asking?.what === 'copy'} onClose={done} />
    </Dialog>
  );
}

const Problem = ({ path, text }) => <p className={s.problem} role="alert"><Icon name="alert" size={15} /><span><b>{path}</b>{text}</span></p>;

const BESIDE = 84;               // px: how long a tall volume is beside the words on a phone, see .stage
const SETTLED = 160;             // ms: it is painted anew once another size has settled

/** The primary database: its books on the desk, at night. named: say that it is the primary one, which goes without saying while it is the only one */
function Stage({ database, named, content, authors, children }) {
  const t = useT();
  const [scene, setScene] = useState(null);
  const stage = useRef(null), hero = useRef(null), words = useRef(null);
  const { w, h = 680, x, foot } = scene ?? {};
  // on a phone it is a strip, with the words beside the books instead of under them
  const strip = w > h;
  // how long the books are: seven of them, and the sky over them, fit over the words
  const size = strip ? BESIDE : Math.round(Math.min(152, Math.max(84, (h - 268) / 1.5)));
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const { clientWidth: w, clientHeight: h } = stage.current, { offsetLeft, offsetTop, offsetWidth, offsetHeight } = hero.current;
      const next = { w, h, x: Math.round(offsetLeft + offsetWidth / 2), foot: offsetTop + offsetHeight };
      setScene((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, SETTLED); });
    ro.observe(stage.current);
    ro.observe(words.current);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, [size]);
  const edge = scene && foot - Math.round(size * 0.27);
  const job = scene && { type: 'study', w, h, edge, pile: { x, y: foot, w: size * 1.12 }, candle: strip ? null : { x: Math.max(36, Math.round(x - size * 1.02)), y: foot - 4, tall: Math.round(size * 0.56) } };
  return (
    <section ref={stage} className={s.stage} style={{ '--edge': scene && `${edge}px` }} data-night="">
      {job && <Painted w={w} h={h} rank={0} job={job} className={s.night} />}
      <span className={s.veil} aria-hidden="true" />
      <h2 className={`${s.title} kai`}>{t('databases.title')}</h2>
      <span ref={hero} className={s.hero}><Books key={database.id || database.path} database={database} authors={authors} pose="lying" size={size} lively rank={0} /></span>
      <div ref={words} className={s.words}>
        {named && <span className={s.role}>{t('databases.primary')}</span>}
        <h3 className={s.name}>{database.name}</h3>
        <Place database={database} />
        <Contents content={content} />
        {children}
      </div>
    </section>
  );
}

/** One that is attached, on its shelf. order: how many are over it · size: of its books */
function Row({ database: d, order, size, content, authors, busy, problem, onRetry, onPromote, onUnmount }) {
  const t = useT();
  const why = useReasons();
  return (
    <li className={s.row} data-id={d.id} style={{ '--i': order }}>
      <Books database={d} authors={authors} size={size} lively />
      <Shelf nr={order} />
      <div className={s.text}>
        <h4 className={s.name}>{d.name}</h4>
        <Place database={d} />
        {d.available ? <Contents content={content} /> : <p className={s.off}><Icon name="alert" size={14} />{problem?.text ?? why.of(d)}</p>}
        {d.available && problem && <Problem {...problem} />}
      </div>
      <div className={s.actions}>
        {/* one that needs a newer PostPock is opened by that when it starts */}
        {d.available ? <Button size="sm" disabled={!!busy} onClick={onPromote}>{t('databases.promote')}</Button>
          : !d.needs && <Button size="sm" icon="refresh" loading={busy === d.id} disabled={!!busy} onClick={onRetry}>{t('databases.mountAgain')}</Button>}
        <Button size="sm" variant="ghost" loading={d.available && busy === d.id} disabled={!!busy} onClick={onUnmount}>{t(d.available ? 'databases.unmount' : 'common.remove')}</Button>
      </div>
    </li>
  );
}

/** Where a database is, and how much room there is left on that drive. */
function Place({ database: { path, free } }) {
  const t = useT();
  const fmt = useFormat();
  return <p className={s.place}><span className={s.path}>{path}</span>{free != null && <span className="num">{t('databases.free', { size: fmt.bytes(free) })}</span>}</p>;
}

/** What is in it: some of the authors by their faces, and how much there is. */
function Contents({ content }) {
  const t = useT();
  const fmt = useFormat();
  return (
    <p className={`${s.contents} num`}>
      {content?.faces.length > 0 && <span className={s.faces} aria-hidden="true">{content.faces.map((a) => <Avatar key={a.id} src={a.avatar} name={a.name} size={22} />)}</span>}
      <span>{content ? t('databases.contains', { authors: fmt.number(content.authors), posts: fmt.number(content.posts), size: fmt.bytes(content.bytes) }) : '\u00a0'}</span>
    </p>
  );
}
