import { useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { mcpKey, useCoversOf } from '../../../bridge/index.js';
import { Painted } from '../../art/land/Painted.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { createStreamStage } from './streamStage.js';
import { lay, middle, placed, strandsOf } from './streams.js';
import s from './Streams.module.css';

const { anyOf, holds, reached } = mcpKey;
const STEP = 24;                     // px: the sky is painted anew for every width, so a little more or less makes no difference
/** How many rings the star has that the streams lead to, by the number of posts that arrive. */
const ringsFor = (posts) => (posts > 1000 ? 4 : posts > 100 ? 3 : posts > 10 ? 2 : 1);

/**
 * What a key reaches, painted: everything in the database comes in on the left, and what gets through the three levels arrives
 * at the star on the right (see streams.js). It only shows what is set elsewhere. children: the cells whose left edges are the
 * gates · ref: { watch(ids) }: bring out the strands of these authors, or of platforms without any
 */
export function Streams({ ref, directory, scope, permissions, children }) {
  const box = useRef(null), canvas = useRef(null), stage = useRef(null);
  const [size, setSize] = useState(null);
  useImperativeHandle(ref, () => ({ watch: (ids) => stage.current?.watch(ids && new Set(ids)) }), []);
  useLayoutEffect(() => {
    stage.current = createStreamStage(canvas.current);
    return () => { stage.current.end(); stage.current = null; };
  }, []);
  useLayoutEffect(() => {
    const el = box.current, cells = () => [...el.querySelectorAll('[data-gate]')];
    const measure = () => setSize((cur) => {
      const next = { w: el.clientWidth, h: el.clientHeight, gates: cells().map((cell) => cell.offsetLeft) };
      return cur && cur.w === next.w && cur.h === next.h && cur.gates.join() === next.gates.join() ? cur : next;
    });
    measure();
    const ro = new ResizeObserver(measure);
    for (const x of [el, ...cells()]) ro.observe(x);
    return () => ro.disconnect();
  }, []);

  const strands = useMemo(() => strandsOf(directory), [directory]);
  const inside = useMemo(() => reached(scope, directory.authors), [scope, directory]);
  const works = !!permissions.export || anyOf(permissions, 'post'), reads = !!permissions.post.view;
  const scene = useMemo(() => {
    if (!size?.w) return null;
    const { w, h, gates } = size, small = w < 560 || h < 130, whose = new Set(inside.map((a) => a.id)), on = directory.platforms.map((p) => holds(scope, p) !== 'off');
    const open = strands.map((x) => ({ ...x, open: [+on[x.platform], +whose.has(x.id), +works] }));
    const area = { y0: h * (small ? 0.5 : 0.45), y1: h - (small ? 12 : 13) }, star = { x: w - (small ? 30 : 66), size: small ? 0.62 : 0.9 };
    return { w, h, small, gates, ...area, star, strands: open, parts: lay(open, area), colours: directory.platforms.map((p) => p.color), rings: ringsFor(inside.reduce((n, a) => n + (a.postCount ?? 0), 0)) };
  }, [size, strands, directory, scope, inside, works]);
  useLayoutEffect(() => { if (scene) stage.current.show(scene); }, [scene]);

  return (
    <div ref={box} className={s.streams} data-small={!!scene?.small} aria-hidden="true">
      <span className={s.plain} />
      {scene && <Painted key={`${Math.ceil(scene.w / STEP)}/${scene.h}`} className={s.sky} w={Math.ceil(scene.w / STEP) * STEP} h={scene.h} rank={1} job={{ type: 'sky', w: Math.ceil(scene.w / STEP) * STEP, h: scene.h, floor: Math.round(scene.h * 1.55), days: [0, scene.h + 40] }} />}
      <canvas ref={canvas} className={s.canvas} />
      <span className={s.veil} />
      {children}
      {scene && <Riders scene={scene} directory={directory} inside={inside} reads={reads && works} />}
    </div>
  );
}

/** What the streams carry: the platforms in front of the first gate, authors behind the second one, and covers of their posts behind the last. */
function Riders({ scene, directory, inside, reads }) {
  const { small, gates: [g0, g1, g2], gates, strands, parts, star } = scene;
  const index = useMemo(() => new Map(strands.map((x, i) => [x.id, i])), [strands]);
  const most = (list, n, widthOf) => new Set([...list].sort((a, b) => widthOf(b) - widthOf(a)).slice(0, n));

  // the middle of all strands of a platform
  const own = Map.groupBy(strands.keys(), (i) => strands[i].platform);
  const marked = most(own.keys(), Math.max(2, Math.min(6, Math.floor((g0 - 20) / 34))), (p) => own.get(p).reduce((sum, i) => sum + strands[i].width, 0));
  const marks = [...marked].sort((a, b) => a - b).map((p, k, all) => {
    const x = placed(k, all.length, 14, Math.max(60, g0 - 62)), [first] = own.get(p), last = own.get(p).at(-1);
    return { platform: directory.platforms[p], x, y: (middle(parts[first], gates, x) + middle(parts[last], gates, x)) / 2, off: !strands[first].open[0] };
  });
  const widthOf = (a) => strands[index.get(a.id)]?.width ?? 0;
  const chosen = most(inside, Math.max(2, Math.min(7, Math.floor((g2 - g1 - 20) / (small ? 30 : 50)))), widthOf);
  const faces = inside.filter((a) => chosen.has(a) && index.has(a.id)).map((a, k, all) => { const x = placed(k, all.length, g1 + 22, g2 - 22); return { a, x, y: middle(parts[index.get(a.id)], gates, x) }; });

  const room = Math.max(0, Math.floor((star.x - 34 - g2 - 18) / (small ? 34 : 54))), count = Math.min(4, room);
  const whose = useMemo(() => inside.filter((a) => a.postCount > 0).slice(0, 4).map((a) => a.id), [inside]);
  const { data: covers } = useCoversOf(reads && count ? whose : [], 4);
  const flow = parts.reduce((sum, p) => sum + p[3].h, 0), yAt = (x) => (flow ? parts.reduce((sum, p) => sum + middle(p, gates, x) * p[3].h, 0) / flow : 0);
  const prints = reads && flow && whose.length ? (covers ?? []).slice(0, count).map((cover, k) => { const x = g2 + 18 + (k + 0.5) * ((star.x - 34 - g2 - 18) / count); return { cover, k, x, y: yAt(x) }; }) : [];
  // nothing is cut off by the lower edge
  const ride = (half) => ({ x, y }) => ({ transform: `translate(${x.toFixed(1)}px, ${Math.min(y, scene.h - half - 4).toFixed(1)}px)` });
  const [mark, face, print] = (small ? [8, 12, 18] : [10, 16, 26]).map(ride);
  return (
    <>
      {marks.map((m) => <span key={m.platform.id} className={s.rider} data-off={m.off} style={mark(m)}><span className={s.mark}><PlatformMark platform={m.platform} size={small ? 16 : 20} /></span></span>)}
      {faces.map((f) => <span key={f.a.id} className={s.rider} style={face(f)}><span className={s.face}><Avatar src={f.a.avatar} name={f.a.name} size={small ? 22 : 30} /></span></span>)}
      {prints.map((p) => <span key={p.cover.id} className={s.rider} style={print(p)}><span className={s.print} data-k={p.k}><Picture src={p.cover.url} eager /></span></span>)}
    </>
  );
}
