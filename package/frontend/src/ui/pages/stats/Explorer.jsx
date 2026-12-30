import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSpace } from '../../../bridge/index.js';
import { Link, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { hash } from '../../art/starry/engine.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Segmented } from '../../components/controls.jsx';
import { Empty, Spinner } from '../../components/feedback.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { Popover } from '../../components/overlay.jsx';
import { showPlatform } from '../home/Library.jsx';
import { KINDS, MEASURES, kindColour, useColours } from './kinds.js';
import { useAmount, useCount } from './amounts.js';
import { FieldMap } from './FieldMap.jsx';
import { LargestFiles } from './LargestFiles.jsx';
import { Outline } from './Outline.jsx';
import { Painted } from '../../art/land/Painted.jsx';
import { ScopePicker } from './ScopePicker.jsx';
import s from './Explorer.module.css';

/** What the map was set to; coming back from a post or an author finds it again. */
const kept = { measure: 'bytes', kind: null, look: 'covers' };

/**
 * What takes up the room: in the whole library, on a platform or of an author. The map, the kinds of files, what the
 * scope consists of, and its largest files all show the same scope, and each leads further into it.
 */
export function Explorer({ platformId, authorId }) {
  const t = useT();
  const scope = useMemo(() => (authorId ? { authorId } : platformId ? { platformId } : {}), [platformId, authorId]);
  const { data: space, error, settled, refetch } = useSpace(scope);
  const [chosen, setMeasure] = useState(kept.measure);
  // every post of an author is one post: there is nothing to divide by
  const measures = authorId ? MEASURES.filter((m) => m !== 'posts') : MEASURES, measure = measures.includes(chosen) ? chosen : measures[0];
  const [kind, setKind] = useState(kept.kind);              // the kind that was picked…
  const [look, setLook] = useState(kept.look);              // what the map shows: the covers, or behind them the kinds of files
  const [glance, setGlance] = useState(null);               // …and the one that is only pointed at
  useEffect(() => { kept.measure = chosen; kept.kind = kind; kept.look = look; }, [chosen, kind, look]);
  // a kind can only be seen behind the covers
  const pick = (next) => { setKind(next); if (next) setLook('kinds'); };
  const lists = useRef(null);
  const toLists = useCallback(() => lists.current.scrollIntoView({ behavior: 'smooth', block: 'start' }), []);
  const kinds = space ? KINDS.filter((k) => space.sum.kinds[k]?.files > 0 || (measure === 'posts' && space.sum.kinds[k]?.posts > 0)) : null;
  // a kind that is not there would leave nothing to see
  const has = !kind || !kinds || kinds.includes(kind);
  useEffect(() => { if (!has) setKind(null); }, [has]);

  if (error && !settled) return <section className={s.wait}><Empty compact title={errorText(t, error)} action={<Button onClick={refetch}>{t('common.retry')}</Button>} /></section>;
  if (space === undefined) return <section className={s.wait} aria-busy="true"><Spinner size={20} /></section>;
  if (!space) return <section className={s.wait}><Empty compact title={t(authorId ? 'author.notFound' : 'stats.noPlatform')} action={<Button onClick={() => navigate(paths.stats())}>{t('stats.whole')}</Button>} /></section>;
  const fileScope = space.author ? { authorId: space.author.id } : space.platform ? { platformId: space.platform.id } : {};
  const fileKind = has ? kind : null;
  return (
    <section aria-label={t('stats.storage.title')} aria-busy={!settled}>
      <ScopeBar space={space} measures={measures} measure={measure} setMeasure={setMeasure} />
      <Summary space={space} look={look} setLook={setLook} />
      <FieldMap space={space} measure={measure} look={look} isolated={glance ?? fileKind} onRest={toLists} />
      <Kinds kinds={kinds} sum={space.sum} measure={measure} picked={kind} onPick={pick} onGlance={setGlance} />
      <div ref={lists} className={s.lists}>
        <Outline space={space} measure={measure} />
        <LargestFiles key={JSON.stringify([fileScope, fileKind])} scope={fileScope} kind={fileKind} />
      </div>
    </section>
  );
}

/** Where in the library this is, and what is measured. It stays in view above the map and the lists. */
function ScopeBar({ space: { platform, author }, measures, measure, setMeasure }) {
  const t = useT();
  const [picking, setPicking] = useState(false);
  const anchor = useRef(null);
  const steps = [
    { key: 'whole', to: paths.stats(), look: <span className={s.wholeMark}><Icon name="layers" size={13} /></span>, name: t('stats.whole') },
    platform && { key: platform.id, to: paths.stats({ platformId: platform.id }), look: <PlatformMark platform={platform} size={20} />, name: platform.name },
    author && { key: author.id, to: paths.stats({ authorId: author.id }), look: <Avatar src={author.avatar} name={author.name} size={22} />, name: <>{author.name}<DatabaseMark id={author.databaseId} size={13} className={s.inDatabase} /></> },
  ].filter(Boolean);
  return (
    <div className={s.bar}>
      <nav className={s.steps} aria-label={t('stats.scope')}>
        {steps.map((x, i) => (
          <span key={x.key} className={s.step}>
            {i > 0 && <Icon name="chevron-right" size={15} className={s.sep} />}
            {i === steps.length - 1
              ? <button ref={anchor} type="button" className={s.here} aria-expanded={picking} aria-haspopup="dialog" onClick={() => setPicking((v) => !v)}>{x.look}<span>{x.name}</span><Icon name="chevron-down" size={15} /></button>
              : <Link to={x.to} className={s.up}>{x.look}<span>{x.name}</span></Link>}
          </span>
        ))}
      </nav>
      <Segmented size="sm" value={measure} onChange={setMeasure} label={t('stats.measure')} options={measures.map((value) => ({ value, label: t(`stats.measures.${value}`) }))} />
      <Popover open={picking} onClose={() => setPicking(false)} anchor={anchor} placement="bottom-start" label={t('stats.scope')} trapFocus={false}>
        <ScopePicker current={author?.id ?? platform?.id ?? null} onPick={(scope) => { setPicking(false); navigate(paths.stats(scope)); }} />
      </Popover>
    </div>
  );
}

/** The scope in a sentence, the way to its own page, and what the map under it shows. */
function Summary({ space: { platform, author, sum }, look, setLook }) {
  const t = useT();
  const count = useCount();
  const parts = [!author && 'authors', 'posts', 'files', 'bytes'].filter(Boolean).map((what) => count(what, sum[what]));
  return (
    <div className={s.summary}>
      <p className="num">{parts.join(t('stats.comma'))}</p>
      {author ? <Link to={paths.author(author.id)} className={s.page}>{t('stats.toAuthor')}<Icon name="arrow-right" size={14} /></Link>
        : platform && <button type="button" className={s.page} onClick={() => showPlatform(platform.id)}>{t('stats.toPlatform')}<Icon name="arrow-right" size={14} /></button>}
      <LookButton look={look} setLook={setLook} />
    </div>
  );
}

/** Opens the covers on the map, or closes them again. Its picture is one of them in little, and does the same. */
function LookButton({ look, setLook }) {
  const t = useT();
  const next = look === 'covers' ? 'kinds' : 'covers';
  return (
    <button type="button" className={s.look} onClick={() => setLook(next)}>
      <svg className={s.door} data-open={look === 'kinds'} width="20" height="15" viewBox="0 0 20 15" aria-hidden="true">
        {['archive', 'video', 'image'].map((k, i) => <rect key={k} x={[0, 8, 14][i]} width={[8, 6, 6][i]} height="15" fill={kindColour(k)} />)}
        <g className={s.panel}><rect width="20" height="15" /><circle cx="14" cy="4.6" r="1.7" /><path d="M0 11.4 6 6.6l4.4 4 2.8-2.2L20 13v2H0Z" /></g>
      </svg>
      {t(`stats.show.${next}`)}
    </button>
  );
}

const SWATCH = { w: 54, h: 38 };
/** The kinds of files: what is planted on the map, and how much of each. One can be picked, which leaves only it. */
function Kinds({ kinds, sum, measure, picked, onPick, onGlance }) {
  const t = useT();
  const amount = useAmount();
  const colours = useColours();
  return (
    <ul className={s.kinds} onPointerLeave={() => onGlance(null)}>
      {kinds.map((k) => (
        <li key={k}>
          <button type="button" className={s.kind} aria-pressed={picked === k} data-off={!!picked && picked !== k} onClick={() => onPick(picked === k ? null : k)}
            onPointerEnter={(e) => { if (e.pointerType === 'mouse') onGlance(k); }} onFocus={(e) => { if (e.currentTarget.matches(':focus-visible')) onGlance(k); }} onBlur={() => onGlance(null)}>
            <Painted w={SWATCH.w} h={SWATCH.h} className={s.swatch}
              job={{ type: 'field', w: SWATCH.w - 8, h: SWATCH.h - 8, seed: hash('swatch', k), strips: [{ kind: k, value: 1 }], colours: { [k]: colours[k] }, dusk: colours.dusk }}>
              <span className={s.wash} style={{ background: kindColour(k) }} />
            </Painted>
            <span className={s.kindText}>
              <span className={s.kindName}>{t(`stats.${measure === 'posts' ? 'mostly' : 'kinds'}.${k}`)}</span>
              <b className="num">{amount(measure, sum.kinds[k][measure])}</b>
              <span className={`${s.kindAlso} num`}>{measure === 'posts' ? '' : amount(measure === 'bytes' ? 'files' : 'bytes', sum.kinds[k][measure === 'bytes' ? 'files' : 'bytes'])}</span>
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}
