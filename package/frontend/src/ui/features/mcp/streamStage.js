// Draws the streams of a key (see streams.js) with single dabs of the brush. They rest as long as nothing changes. When
// something is chosen, its strand breaks through the gate and runs on, and the others make room; what is taken out dries up
// from its far end. Until the dabs are painted, and where that is not possible, plain lines stand in for them.
import { STAR, starWidth } from '../../art/land/night.js';
import { DAB } from '../../art/land/dabs.js';
import { lightsOf } from '../../art/land/inks.js';
import { density, order } from '../../art/land/studio.js';
import { css, hash, rng } from '../../art/starry/engine.js';
import { calm, clamp01, easeInOut, mix } from '../../lib/motion.js';
import { at, lay, middle, swell } from './streams.js';

const RUN_MS = 1000, LOOK_MS = 180, DONE = -1e9;
const FLOW = 0.3;                    // how far the dabs run with each change, as a share of the part they are in
const DRY = [14, 90];                // px before the place where a strand ends: no dab at all, and from where on they get fainter
const SPREAD = 46;                   // px² for each dab
const GOLD = '244, 222, 138';

export function createStreamStage(canvas) {
  const c = canvas.getContext('2d'), S = 2, stars = order('stars', { type: 'stars', S }, 1);
  let scene = null, d = 1;           // d: pixels to a px of the page
  let ink = null, coming = null;     // the dabs in use, and those that are being painted for other colours: { colours, sheet }
  let strands = [];                  // as in the scene, each with was and will: { open, reach }, before and after the change that is under way
  let start = DONE, phase = 0;       // phase: how far the dabs have run so far, see FLOW
  let star = { was: { y: 0, light: 0, rings: 0 }, will: { y: 0, light: 0, rings: 0 } };
  let focus = null, last = null, look = { from: 0, to: 0, start: DONE };      // whose strands are looked at; last: until they fade
  let raf = 0;

  /** The dabs of a strand between two gates, always the same ones in the same order: where there is less of it, the last ones are missing. */
  const bundles = new Map();
  function dabsOf(id, part, n) {
    const key = `${id}/${part}`, list = bundles.get(key) ?? [];
    if (!list.length) bundles.set(key, list);
    for (let k = list.length; k < n; k++) {
      const R = rng(hash(id, part, k));
      list.push({ order: R(), along: (k * 0.618034 + hash(id, part) / 2 ** 32) % 1, across: R(), stray: R() < 0.16 ? (R() - 0.5) * 15 : (R() - 0.5) * 3.4, tilt: (R() - 0.5) * 0.2, tone: R(), late: R(), kind: (R() * DAB.kinds) | 0, long: mix(18, 44, R()) });
    }
    return list;
  }
  /** Have the dabs painted in these colours. Until they are, those from before go on, and lines stand in for a colour they do not have. */
  function mixInks(colours) {
    if ((coming ?? ink)?.colours.join() === colours.join()) return;
    coming?.sheet.release();
    const next = { colours, sheet: order('dabs|' + colours, { type: 'dabs', S, colours }, 0) };
    coming = next;
    next.sheet.ready.then(() => { if (coming !== next) return; ink?.sheet.release(); ink = next; coming = null; wake(); }, () => { /* lines will do */ });
  }

  const progress = (now) => clamp01((now - start) / RUN_MS), looking = (now) => mix(look.from, look.to, clamp01((now - look.start) / LOOK_MS));
  const between = ({ was, will }, t) => ({ open: will.open.map((to, i) => mix(was.open[i], to, t)), reach: mix(was.reach, will.reach, t) });
  const starAt = (t) => { const k = clamp01((t - 0.5) / 0.5); return { y: mix(star.was.y, star.will.y, t), light: mix(star.was.light, star.will.light, k), rings: k < 0.5 ? star.was.rings : star.will.rings }; };
  /** How far a strand gets, in px. */
  const reachOf = (open) => { const gate = open.findIndex((o) => !o); return gate < 0 ? scene.star.x + 30 : scene.gates[gate]; };

  /** next: { w, h, y0, y1, gates, star: { x, size }, colours, strands (each with open: [0|1 × 3]), rings } */
  function show(next) {
    const now = performance.now(), sized = !scene || scene.w !== next.w || scene.h !== next.h || d !== density(), t = easeInOut(progress(now));
    const before = new Map(strands.map((s) => [s.id, between(s, t)])), shone = starAt(t);
    scene = next;
    if (sized) { d = density(); canvas.width = Math.round(next.w * d); canvas.height = Math.round(next.h * d); }
    mixInks([...new Set(next.colours)]);
    strands = next.strands.map((s) => { const will = { open: s.open, reach: reachOf(s.open) }; return { ...s, will, was: (!sized && before.get(s.id)) || (sized ? will : { open: [0, 0, 0], reach: scene.gates[0] }) }; });
    const parts = lay(strands, next), sum = parts.reduce((all, p) => all + p[3].h, 0);
    const y = sum ? parts.reduce((all, p) => all + middle(p, next.gates, next.star.x) * p[3].h, 0) / sum : (next.y0 + next.y1) / 2 + swell(next.star.x);
    star = { was: star.was, will: { y, light: sum ? 1 : 0, rings: sum ? next.rings : 1 } };
    star.was = sized ? star.will : shone;
    const changed = strands.some(({ was, will }) => was.reach !== will.reach || will.open.some((o, i) => o !== was.open[i]));
    if (sized || calm()) start = DONE;
    else if (changed) { if (start !== DONE) phase = (phase + FLOW * t) % 1; start = now; }          // the dabs go on from where they are
    wake();
  }

  function draw(now) {
    const t = progress(now), eased = easeInOut(t), { gates } = scene, seen = looking(now), watched = focus ?? last;
    const flow = (phase + (start === DONE ? 0 : FLOW * eased)) % 1, ends = [...gates, scene.star.x];
    const sheet = ink?.sheet.picture, rows = scene.colours.map((hex) => ink?.colours.indexOf(hex) ?? -1), plain = (platform) => css(lightsOf(scene.colours[platform]).base[0]);
    const moved = strands.map((s) => ({ ...s, ...between(s, eased) })), parts = lay(moved, scene), list = [];
    moved.forEach((s, i) => {
      for (let part = 0; part < 4; part++) {
        const from = part ? gates[part - 1] - 24 : -20, to = ends[part] + (part < 3 ? 8 : 0), high = parts[i][part].h, n = ((to - from) * Math.max(high, 2.6)) / SPREAD, share = high < 2.6 ? high / 2.6 : 1;
        if (high < 0.02 || s.reach <= from) break;
        // of a strand that is thinner than a brush there are only some dabs
        const many = Math.floor(n * share + (hash(s.id, part, 'n') % 997) / 997);
        const bundle = dabsOf(s.id, part, many);
        for (let k = 0; k < many; k++) {
          const dab = bundle[k], x = from + ((dab.along + flow) % 1) * (to - from), left = s.reach - x;
          const dry = s.reach > ends[3] ? 1 : clamp01((left - DRY[0]) / DRY[1]);
          if (dry > 0) list.push({ dab, s, parts: parts[i], part, x, dry });
        }
      }
    });
    list.sort((a, b) => a.dab.order - b.dab.order);
    c.setTransform(1, 0, 0, 1, 0, 0);
    c.clearRect(0, 0, canvas.width, canvas.height);
    c.lineCap = 'round';
    for (const { dab, s, parts: own, part, x, dry } of list) {
      const here = at(own, gates, x), ahead = at(own, gates, x + 4), thick = Math.min(8.4, Math.max(4.2, here.h * 0.8 + 2.5));
      const place = (p, px) => { const inset = Math.min(p.h / 2, thick * 0.28); return p.y + inset + dab.across * (p.h - 2 * inset) + swell(px) + dab.stray; };
      const y = place(here, x), turn = Math.atan2(place(ahead, x + 4) - y, 4) + dab.tilt, stops = s.reach < ends[3], mine = watched?.has(s.id);
      const late = part === 3 ? clamp01(((x - gates[2]) / (ends[3] - gates[2])) * 1.15) ** 2 : 0, bright = dab.tone + (stops ? -0.3 : 0) + (mine ? 0.35 * seen : 0);
      c.globalAlpha = dry * (Math.abs(dab.stray) > 1.7 ? 0.66 : 1) * (stops ? 0.84 : 1) * (watched && !mine ? 1 - 0.74 * seen : 1);
      c.setTransform(d * Math.cos(turn), d * Math.sin(turn), -d * Math.sin(turn), d * Math.cos(turn), x * d, y * d);
      const cream = dab.late < late, row = cream ? ink?.colours.length : rows[s.platform];
      if (sheet && row >= 0) c.drawImage(sheet, ((bright < 0.22 ? 0 : bright < 0.74 ? 1 : 2) * DAB.kinds + dab.kind) * DAB.w * S, row * DAB.h * S, DAB.w * S, DAB.h * S, -dab.long / 2, -thick * 0.78, dab.long, thick * 1.56);
      else { c.strokeStyle = cream ? '#f0e6c4' : plain(s.platform); c.lineWidth = thick * 0.8; c.beginPath(); c.moveTo(-dab.long * 0.4, 0); c.lineTo(dab.long * 0.4, 0); c.stroke(); }
    }
    drawStar(starAt(eased));
    c.globalAlpha = 1;
    return t < 1 || clamp01((now - look.start) / LOOK_MS) < 1;
  }

  /** Where it all leads: dark as long as nothing arrives. */
  function drawStar({ y, light, rings }) {
    const { x, size } = scene.star, wide = starWidth(rings) * size;
    c.setTransform(d, 0, 0, d, x * d, y * d);
    c.globalAlpha = 1;
    const glow = c.createRadialGradient(0, 0, 2, 0, 0, wide * 0.95);
    glow.addColorStop(0, `rgba(${GOLD}, ${0.08 + 0.5 * light})`); glow.addColorStop(1, `rgba(${GOLD}, 0)`);
    c.fillStyle = glow; c.fillRect(-wide, -wide, 2 * wide, 2 * wide);
    c.globalAlpha = 0.24 + 0.76 * light;
    const sheet = stars.picture;
    if (!sheet) { c.fillStyle = 'rgb(252, 244, 206)'; c.beginPath(); c.arc(0, 0, 8 * size, 0, 7); c.fill(); return; }
    const one = sheet.width / STAR.rings, box = STAR.size * size;
    c.drawImage(sheet, rings * one, one, one, one, -box / 2, -box / 2, box, box);
  }

  function frame(now) {
    raf = 0;
    if (!scene?.w) return;
    if (draw(now)) { wake(); return; }
    if (start !== DONE) { phase = (phase + FLOW) % 1; start = DONE; for (const s of strands) s.was = s.will; star.was = star.will; }
    if (!look.to) last = null;
  }
  function wake() { raf ||= requestAnimationFrame(frame); }
  stars.ready.then(wake, () => { /* a dot will do */ });

  return {
    show,
    /** Whose strands are looked at: a Set of IDs, or null. The others step back. */
    watch(ids) {
      const now = performance.now();
      if (ids) last = ids;
      if (!!ids !== !!focus) look = { from: looking(now), to: ids ? 1 : 0, start: calm() ? DONE : now };
      focus = ids;
      if (scene) wake();
    },
    end() { cancelAnimationFrame(raf); raf = -1; coming?.sheet.release(); ink?.sheet.release(); stars.release(); coming = ink = null; },
  };
}
