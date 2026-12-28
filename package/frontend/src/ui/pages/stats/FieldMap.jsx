import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { prepareSpace } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { divide, stripAt } from '../../art/land/strips.js';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Portal } from '../../components/overlay.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { byKind, kindColour, useColours } from './kinds.js';
import { useAmount, useCount } from './amounts.js';
import { planFields } from './fieldPlan.js';
import { createFieldStage } from './fieldStage.js';
import s from './FieldMap.module.css';

const CALM_MS = 15_000;
/** The narrower scope inside a wider one: where it lies on the plan of the wider one. */
function landOf(plan, { platform, author }) {
  const blocks = author ? plan.blocks.filter((b) => b.key === author.id || b.part.id === platform.id || b.key === 'rest') : plan.blocks.filter((b) => b.key === platform.id || b.key === 'rest');
  const fields = blocks.flatMap((b) => b.fields);
  return (author && fields.find((f) => f.part.id === author.id)) ?? blocks.find((b) => b.key === (author ?? platform).id) ?? fields.find((f) => f.part.rest) ?? blocks[0] ?? null;
}
/** How to get from one scope to the next: into a part of it, back out of one, or somewhere else altogether. */
function wayBetween(from, to) {
  const depth = (x) => (x.author ? 2 : x.platform ? 1 : 0), inside = (inner, outer) => depth(inner) > depth(outer) && (!outer.platform || inner.platform.id === outer.platform.id);
  if (from.platform?.id === to.platform?.id && from.author?.id === to.author?.id) return 'morph';
  return inside(to, from) ? 'down' : inside(from, to) ? 'up' : 'cut';
}

/** Is it about something else, or so different that it is another database, rather than the same one after a few more posts? */
const isOther = (a, b) => wayBetween(a, b) !== 'morph' || ['posts', 'files', 'bytes'].some((k) => Math.abs(a.sum[k] - b.sum[k]) > 0.05 * Math.max(a.sum[k], b.sum[k]));
/** The numbers for the map. While a sync goes on they change all the time, and the fields would never lie still. */
function useCalmly(space) {
  const [shown, setShown] = useState(space), since = useRef(0), other = isOther(shown, space);
  if (other) setShown(space);
  useEffect(() => { since.current = Date.now(); }, [shown]);
  useEffect(() => {
    if (shown === space) return undefined;
    const id = setTimeout(() => setShown(space), Math.max(0, CALM_MS - (Date.now() - since.current)));
    return () => clearTimeout(id);
  }, [shown, space]);
  return other ? space : shown;
}

/**
 * What takes up the room, as fields seen from above: as large as what they stand for, planted with the kinds of files
 * that are on them, and in front of them the covers. Every name and every field leads to where it belongs.
 * look: 'covers', or 'kinds' for what is behind them
 * isolated: the only kind to be seen, or null · onRest: for what is too small to be shown on its own
 */
export function FieldMap({ space: latest, measure, look, isolated, onRest }) {
  const t = useT();
  const space = useCalmly(latest);
  const colours = useColours();
  const box = useRef(null), canvas = useRef(null), stage = useRef(null), before = useRef(null);
  const [width, setWidth] = useState(0);
  const [tip, setTip] = useState(null);               // { field, block, strip }
  const card = useRef(null);
  const narrow = useNarrow(), w = width, h = narrow ? 500 : Math.round(Math.min(560, Math.max(420, w * 0.4)));
  const plan = useMemo(() => (w ? planFields(space, measure, { w, h, narrow }) : null), [space, measure, w, h, narrow]);

  useLayoutEffect(() => {
    let timer = 0;
    setWidth(Math.floor(box.current.clientWidth));
    const ro = new ResizeObserver(([e]) => { clearTimeout(timer); timer = setTimeout(() => setWidth(Math.floor(e.contentRect.width)), 160); });
    ro.observe(box.current);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, []);
  useEffect(() => {
    const own = createFieldStage(canvas.current);
    stage.current = own; before.current = null;
    return () => own.end();
  }, []);
  useEffect(() => { stage.current.reveal(look === 'kinds'); }, [look]);
  useLayoutEffect(() => {
    if (!plan) return;
    const was = before.current, how = was ? wayBetween(was.space, space) : 'cut';
    const land = how === 'down' ? landOf(was.plan, space) : how === 'up' ? landOf(plan, was.space) : null;
    stage.current.show(plan, { how, land, colours });
    before.current = { plan, space };
    if (how !== 'morph') setTip(null);
  }, [plan, colours]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { stage.current.isolate(isolated); }, [isolated]);

  // ---------------------------------------------------------------- pointing at a field
  const place = (x, y) => { if (card.current) { card.current.style.setProperty('--x', `${x}px`); card.current.style.setProperty('--y', `${y}px`); card.current.dataset.below = y < 230; } };
  const seen = useRef({ x: 0, y: 0 });
  useLayoutEffect(() => { if (tip) place(seen.current.x, seen.current.y); }, [tip]);
  const point = useCallback((e, block, field) => {
    const r = e.currentTarget.getBoundingClientRect(), keyed = e.type === 'focus', x = keyed ? r.left + r.width / 2 : e.clientX, y = keyed ? r.top + 8 : e.clientY;
    if (keyed && !e.currentTarget.matches(':focus-visible')) return;
    if (e.pointerType === 'touch') return;
    seen.current = { x, y };
    place(x, y);
    const strip = field && !keyed && look === 'kinds' ? field.strips[stripAt(divide(field), x - r.left, y - r.top)]?.kind ?? null : null;
    if (field && e.type !== 'pointermove') {
      stage.current.point(field.key, y - r.top);
      const next = scopeOf(field.part, block);
      if (next) prepareSpace(next);
    }
    setTip((cur) => (cur && cur.block === block && cur.field === field && cur.strip === strip ? cur : { block, field, strip }));
  }, [look]);
  const leave = useCallback(() => { setTip(null); stage.current.point(null); }, []);

  return (
    <div ref={box} className={s.map} style={{ height: h }}>
      <canvas ref={canvas} className={s.canvas} aria-hidden="true" />
      {plan && <Names key={`${space.platform?.id}:${space.author?.id}`} plan={plan} measure={measure} point={point} leave={leave} onRest={onRest} />}
      {plan && !plan.blocks.some((block) => block.fields.length) && <p className={s.none}>{t('stats.nothingOfThat')}</p>}
      {tip && <Portal><Tip ref={card} tip={tip} space={space} measure={measure} /></Portal>}
    </div>
  );
}

/** The scope a part of the map opens, or null when it leads to a page. */
function scopeOf(part, block) {
  if (part.rest) return part.type === 'author' && block.part?.type === 'platform' ? { platformId: block.part.id } : part.type === 'post' && block.part?.type === 'author' ? { authorId: block.part.id } : null;
  return part.type === 'platform' ? { platformId: part.id } : part.type === 'author' ? { authorId: part.id } : null;
}
function leadsTo(part, block) {
  const scope = scopeOf(part, block);
  if (scope) return paths.stats(scope);
  return part.type === 'post' && !part.rest ? paths.post(part.id) : null;
}

/** A link to where a part belongs; what is only a rest leads to the list that has all of it. */
const Way = ({ to, onRest, ...props }) => (to ? <Link to={to} {...props} /> : <button type="button" onClick={onRest} {...props} />);

/** Everything that is written on the map, and can be pressed on it. It only changes with the plan. */
const Names = memo(function Names({ plan, measure, point, leave, onRest }) {
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const nameOf = (part, narrow) => (part.rest ? t(narrow ? 'stats.restShort' : `stats.rest.${part.type}`, { n: fmt.number(part.rest) }) : part.name);
  const pointing = (block, field) => ({ onPointerEnter: (e) => point(e, block, field), onPointerMove: (e) => point(e, block, field), onPointerLeave: leave, onFocus: (e) => point(e, block, field), onBlur: leave });
  return (
    <div className={s.names}>
      {plan.blocks.map((block) => {
        const { part } = block;
        return (
          <div key={block.key} className={s.block} style={{ left: block.x, top: block.y, width: block.w, height: block.h }}>
            {block.named && (
              <Way to={leadsTo(part, block)} onRest={onRest} className={s.head} {...pointing(block, null)}>
                <Look part={part} size={16} />
                <span className={s.name}>{nameOf(part, block.w < 118)}</span>
                {block.w > 128 && <span className={`${s.value} num`}>{amount(measure, part[measure])}</span>}
              </Way>
            )}
            {block.fields.map((f) => {
              // a narrow field has only the picture of its author, or the mark of its platform
              const own = f.part, pictured = !own.rest && (own.type === 'author' || own.type === 'platform');
              // posts differ by a few files only: there the number is what tells them apart, and stands on every field that has room for it
              const counted = own.type === 'post' && !own.rest && measure === 'files' && !block.part && f.w >= 44 && f.h >= 32;
              const named = f.h >= 32 && f.w >= (own.rest ? 54 : pictured ? 108 : 84);
              const tagged = !(f.whole && block.named) && (named || counted || (pictured && f.w >= 30 && f.h >= 28));
              return (
                <Way key={f.key} to={leadsTo(own, block)} onRest={onRest} className={s.field} style={{ left: f.x - block.x, top: f.y - block.y, width: f.w, height: f.h }}
                  aria-label={`${nameOf(own)}, ${amount(measure, own[measure])}`} {...pointing(block, f)}>
                  {tagged && <span className={s.tag} data-bare={!named && !counted} data-stacked={named && counted && f.w < 150 && f.h >= 56} aria-hidden="true"><Look part={own} size={named ? 16 : 20} />{named && <span className={s.label}>{nameOf(own, f.w < 124)}</span>}{(counted || (named && f.w > 190)) && <b className="num">{counted && f.w < 70 ? fmt.number(own.files) : amount(measure, own[measure])}</b>}</span>}
                </Way>
              );
            })}
          </div>
        );
      })}
    </div>
  );
});

/** What platforms and authors are known by. */
function Look({ part, size }) {
  if (part.rest) return null;
  return part.type === 'platform' ? <PlatformMark platform={part} size={size} /> : part.type === 'author' ? <Avatar src={part.avatar} name={part.name} size={size} /> : null;
}

/** What a field stands for, beside the pointer: its name, how much it is, and of what. */
function Tip({ ref, tip: { block, field, strip }, space, measure }) {
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const count = useCount();
  const part = (field ?? block).part, whose = field && !field.whole && block.part && !block.part.rest ? block.part : null;
  const name = part.rest ? t(`stats.rest.${part.type}`, { n: fmt.number(part.rest) }) : part.name, share = part[measure] / space.sum[measure], within = space.author ?? space.platform;
  const also = ['posts', 'files', 'bytes'].filter((m) => m !== measure && part[m] > 0 && !(part.type === 'post' && !part.rest && m === 'posts'));
  return (
    <div ref={ref} className={s.tip} role="tooltip">
      <div className={s.tipHead}>
        {part.cover && !part.rest ? <Picture src={part.cover} className={s.tipCover} /> : <Look part={part} size={28} />}
        <div className={s.tipName}><b>{name}</b>{whose && <span>{whose.name}</span>}</div>
      </div>
      <p className={`${s.tipSum} num`}><b>{amount(measure, part[measure])}</b><span>{t(within ? 'stats.shareOf' : 'stats.shareOfAll', { share: fmt.percent(share), whole: within?.name })}</span></p>
      {also.length > 0 && <p className={`${s.tipAlso} num`}>{also.map((m) => count(m, part[m])).join(' · ')}</p>}
      <ul className={`${s.tipKinds} num`}>
        {byKind(part, measure).map((x) => <li key={x.kind} data-on={x.kind === strip}><i style={{ background: kindColour(x.kind) }} />{t(`stats.kinds.${x.kind}`)}<b>{amount(measure, x.value)}</b></li>)}
      </ul>
    </div>
  );
}
