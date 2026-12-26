// The night over the days, drawn on two canvases: the painted scenery (sky, wind and land), and before it what lives:
// the stars, sparks carried along by the wind, and the day that is pointed at. Until the scenery is painted the page
// shows a plain drawing of it (see Panorama.jsx). When something else is counted, or there are newer numbers, the stars
// grow and shrink, and wind and land are bent into their new lines, until they have been painted anew.
import { curveFn } from '../../art/starry/engine.js';
import { HOUSE, STAR, starWidth } from '../../art/land/night.js';
import { density, order } from '../../art/land/studio.js';
import { calm, clamp01, easeInOut, easeOut, mix } from '../../lib/motion.js';

const TURN_MS = 900, COVER_MS = 420, STAR_MS = 760, DONE = -1e9;
const REST_MS = 6000;                  // without newer numbers, before they are painted: a sync brings some every few seconds
const STEP = 4;                        // px: the width of the columns that wind and land are bent in
const CREAM = '246, 240, 222', GOLD = '244, 222, 138';
const RIM = [14, 26];                  // px above and below the edge of the land that are moved, but not stretched

/** Have the scenery of a night painted: { night, sky, wind, land }; at: the line that wind and land were painted along. */
function scenery(night, S) {
  const { w, h, wind, land, base, windBase, top, bottom } = night, id = `${w}@${S}`, dots = (line) => line.map((p) => p.map((n) => Math.round(n * 2) / 2));
  const windTop = Math.floor(windBase - 48 - 28), landTop = Math.floor(base - 128 - RIM[0]);
  const lines = { wind: dots(wind), land: dots(land) };
  return {
    night,
    sky: { y: 0, picture: order(`sky|${id}|${top}|${bottom}|${base}`, { type: 'sky', S, w, h: base + 16, floor: base, days: [top, bottom] }, 0) },
    wind: { y: windTop, at: curveFn(lines.wind), picture: order(`wind|${id}|${windTop}|${lines.wind}`, { type: 'wind', S, w, h: windBase + 28 - windTop, y: windTop, line: lines.wind }, 0) },
    land: { y: landTop, at: curveFn(lines.land), picture: order(`land|${id}|${base}|${lines.land}`, { type: 'land', S, w, h: h - landTop, y: landTop, line: lines.land, base }, 0) },
  };
}
const PARTS = ['sky', 'wind', 'land'];
const painted = (scene) => PARTS.every((k) => scene[k].picture.picture);
const release = (scene) => { for (const k of PARTS) scene?.[k].picture.release(); };

export function createNightStage(scenic, live, onPainted) {
  const back = scenic.getContext('2d'), front = live.getContext('2d');
  let night = null, S = 1, dpr = 1;
  let shown = null;                    // the scenery on the canvas
  let coming = null;                   // the scenery that is being painted, and will cover it
  let goal = null;                     // { wind, land }: the lines of the night, as functions of x
  let turn = null;                     // { from: { wind, land }, start } while the lines move there
  let cover = null;                    // when `coming` began to cover `shown`
  let stars = new Map();               // day → { x, y, d (now), from, to, start, k (how far it swells under the pointer), turn, pace }
  let sheet = null, homes = null, sparks = [], point = null, picked = null;
  let raf = 0, later = 0, visible = true, tick = 0;
  let still = false;                   // the scenery is on the canvas as it should be
  let busy = true;                     // something else is moving that has to be drawn at full speed

  // ---------------------------------------------------------------- what to show
  function show(next) {
    const now = performance.now(), before = night, sized = !before || before.w !== next.w || before.h !== next.h || dpr !== density();
    const newer = !sized && before.metric === next.metric && before.count === next.count, from = shown && linesAt(now);
    dpr = density(); S = Math.min(dpr, 5120 / next.w);
    night = next;
    goal = { wind: curveFn(next.wind), land: curveFn(next.land) };
    if (sized) for (const cv of [scenic, live]) { cv.width = Math.round(next.w * dpr); cv.height = Math.round(next.h * dpr); }
    sheet ??= sprites('stars', 0);
    homes ??= sprites('houses', 1);
    moveStars(before, now);

    if (sized) {                       // nothing to go on from: the plain drawing is there until this is painted
      release(shown); shown = null; turn = null;
      if (before) onPainted(false);
    } else if (shown) turn = { from, start: calm() ? DONE : now };
    // what is being painted already is finished in any case: it can be bent to newer numbers as well
    clearTimeout(later);
    if (newer) later = setTimeout(paint, REST_MS); else paint();
    still = false;
    sparks = Array.from({ length: Math.round(next.w / 70) }, (_, i) => { const r = (n) => { const s = Math.sin((i + 1) * n) * 43758.5453; return s - Math.floor(s); }; return { x: r(12.9) * (next.w + 80), v: 24 + 34 * r(39.3), off: (r(73.1) - 0.5) * 20, l: 9 + 15 * r(21.7), a: 0.3 + 0.5 * r(55.9) }; });
    stir();
  }
  function paint() {
    release(coming);
    const scene = scenery(night, S);
    coming = scene; cover = null;
    Promise.all(PARTS.map((k) => scene[k].picture.ready)).then(() => {
      if (coming !== scene) return;
      if (!shown) { shown = scene; coming = null; drawScenery(performance.now()); onPainted(true); } else { still = false; wake(); }
    }, () => { /* the plain drawing stays */ });
  }

  /** A sheet of small pictures, for as long as the stage is there. */
  function sprites(type, rank) { const own = order(type, { type, S: 2 }, rank); own.ready.then(stir, () => { /* stars stay plain, houses away */ }); return own; }

  function moveStars(before, now) {
    const old = stars, quiet = calm();
    stars = new Map();
    for (const s of night.stars) {
      const was = old.get(s.day), at = was && place(was, now), to = { x: s.x, y: s.y, d: s.d };
      const from = at ?? { ...to, d: 0 };
      // the first time they light up one after the other, from the past to today
      const delay = before ? 0 : (s.i / night.count) * 700;
      if (s.d || from.d) stars.set(s.day, { from, to, start: quiet ? DONE : now + delay, k: was?.k ?? 0, turn: was?.turn ?? (s.i * 2.39996) % 6.283, pace: 0.5 + ((s.i * 7) % 11) / 11, i: s.i });
    }
    if (before) for (const [day, was] of old) if (!stars.has(day)) { const at = place(was, now); if (at.d > 0.5) stars.set(day, { ...was, from: at, to: { ...at, d: 0 }, start: now, gone: true }); }
  }
  function place(s, now) { const t = easeOut(clamp01((now - s.start) / STAR_MS)); return { x: mix(s.from.x, s.to.x, t), y: mix(s.from.y, s.to.y, t), d: mix(s.from.d, s.to.d, t) }; }

  // ---------------------------------------------------------------- scenery
  /** The lines of wind and land at this moment, as functions of x. */
  function linesAt(now) {
    const to = goal, t = turn ? easeInOut(clamp01((now - turn.start) / TURN_MS)) : 1;
    if (t >= 1) return to;
    const { from } = turn;
    return { wind: (x) => mix(from.wind(x), to.wind(x), t), land: (x) => mix(from.land(x), to.land(x), t) };
  }
  /** → is it still moving? */
  function drawScenery(now) {
    if (!shown) return false;
    const { w, h } = night, lines = linesAt(now), turning = lines !== goal;
    if (!turning) turn = null;
    back.setTransform(dpr, 0, 0, dpr, 0, 0);
    back.clearRect(0, 0, w, h);
    const put = ({ y, picture: { picture: p } }) => back.drawImage(p, 0, y, p.width / S, p.height / S);
    const draw = (scene) => {
      put(scene.sky);
      if (scene.night === night && !turning) { put(scene.wind); put(scene.land); } else { bend(scene.wind, lines.wind); bend(scene.land, lines.land, h); }
    };
    draw(shown);
    if (turning || !coming || !painted(coming)) return turning;
    cover ??= calm() ? DONE : now;
    const over = clamp01((now - cover) / COVER_MS);
    back.globalAlpha = easeOut(over);
    draw(coming);
    back.globalAlpha = 1;
    if (over < 1) return true;
    release(shown); shown = coming; coming = null; cover = null;
    return false;
  }
  /** Draw a painted strip so that its line lies on another one: in narrow columns, each moved up or down. foot: stretched to there. */
  function bend({ y, at, picture: { picture: p } }, line, foot) {
    for (let x = 0; x < night.w; x += STEP) {
      const was = at(x + STEP / 2), by = line(x + STEP / 2) - was, sx = x * S, sw = Math.min(STEP * S, p.width - sx), wide = sw / S + 0.35;
      if (sw <= 0) break;
      const cut = foot == null ? p.height : Math.min(p.height, (was + RIM[1] - y) * S);
      back.drawImage(p, sx, 0, sw, cut, x, y + by, wide, cut / S);
      if (foot != null && cut < p.height) back.drawImage(p, sx, cut, sw, p.height - cut, x, y + by + cut / S - 0.35, wide, foot - (y + by + cut / S) + 0.35);
    }
  }

  // ---------------------------------------------------------------- what lives
  function drawStar(x, y, d, angle, i, alpha = 1) {
    if (d < 0.4) return;
    const glow = front.createRadialGradient(x, y, d * 0.12, x, y, d * 0.85);
    glow.addColorStop(0, `rgba(${GOLD}, ${0.34 * alpha})`); glow.addColorStop(1, `rgba(${GOLD}, 0)`);
    front.fillStyle = glow;
    front.beginPath(); front.arc(x, y, d * 0.85, 0, 7); front.fill();
    const stars5 = sheet.picture, rings = Math.min(STAR.rings - 1, Math.max(0, Math.floor(d / 5.8)));
    if (!stars5) { front.fillStyle = `rgba(252, 244, 206, ${0.92 * alpha})`; front.beginPath(); front.arc(x, y, d * 0.3, 0, 7); front.fill(); return; }
    const one = stars5.width / STAR.rings, size = (d / starWidth(rings)) * STAR.size;
    front.save();
    front.translate(x, y); front.rotate(angle); front.globalAlpha = alpha;
    front.drawImage(stars5, rings * one, (i % STAR.variants) * one, one, one, -size / 2, -size / 2, size, size);
    front.restore();
  }

  function drawLife(now) {
    const quiet = calm(), t = quiet ? 0 : now / 1000, lines = linesAt(now);
    busy = false;
    front.setTransform(dpr, 0, 0, dpr, 0, 0);
    front.clearRect(0, 0, night.w, night.h);
    front.imageSmoothingQuality = 'high';
    front.lineCap = 'round';

    if (!quiet && shown) for (const s of sparks) {
      const x = ((s.x + s.v * t) % (night.w + 80)) - 40, at = (u) => lines.wind(Math.min(night.w, Math.max(0, u))) + s.off;
      front.strokeStyle = `rgba(${CREAM}, ${s.a * (0.55 + 0.45 * Math.sin(t * 1.3 + s.x))})`; front.lineWidth = 1.7;
      front.beginPath(); front.moveTo(x - s.l, at(x - s.l)); front.quadraticCurveTo(x, at(x), x + s.l, at(x + s.l)); front.stroke();
    }

    if (homes.picture) night.houses.forEach((house, k) => {
      const scale = (night.narrow ? 0.46 : 0.6) * (point?.house === k ? 1.18 : 1), w = HOUSE.w * scale, h = HOUSE.h * scale, px = homes.picture.width / HOUSE.kinds;
      // its lower side stands on the ground; the other one digs into the slope
      const y = Math.max(lines.land(house.x - w * 0.24), lines.land(house.x + w * 0.24)) + 2;
      front.drawImage(homes.picture, (k % HOUSE.kinds) * px, 0, px, homes.picture.height, house.x - HOUSE.middle * scale, y - HOUSE.foot * scale, w, h);
    });

    // days on which there was nothing: only their place
    if (night.cell > 7) { front.fillStyle = `rgba(${CREAM}, 0.34)`; for (const s of night.stars) if (!s.d) { front.beginPath(); front.arc(s.x, s.y, 1, 0, 7); front.fill(); } }

    const aim = picked ?? point, focus = aim?.i != null && night.stars[aim.i];
    if (focus) {
      const x = night.xOf(aim.i), marks = [lines.wind(x), lines.land(x)];
      front.strokeStyle = `rgba(${CREAM}, 0.5)`; front.lineWidth = 1;
      front.beginPath(); front.moveTo(focus.x, focus.y + focus.d / 2 + 4); front.lineTo(x, marks[1] - 5); front.stroke();
      for (const y of marks) { front.fillStyle = 'rgba(19, 32, 78, 0.9)'; front.beginPath(); front.arc(x, y, 5, 0, 7); front.fill(); front.fillStyle = `rgb(${CREAM})`; front.beginPath(); front.arc(x, y, 3, 0, 7); front.fill(); }
    }

    for (const [day, s] of stars) {
      const p = place(s, now), age = now - s.start;
      if (age < STAR_MS) busy = true; else if (s.gone) { stars.delete(day); continue; }
      const near = point?.inRows ? Math.exp(-((p.x - point.x) ** 2 + (p.y - point.y) ** 2) / 1100) : 0, wish = Math.max(near * 0.5, focus?.i === s.i && !s.gone ? 0.62 : 0);
      s.k = quiet ? wish : s.k + (wish - s.k) * 0.22;
      if (Math.abs(wish - s.k) > 0.01) busy = true;
      const breath = quiet || p.d < 11 ? 0 : 0.045 * Math.sin(t * (0.8 + s.pace) + s.turn * 3);
      drawStar(p.x, p.y, p.d * (1 + breath) * (1 + s.k * Math.min(1, 15 / Math.max(8, p.d))), s.turn + (quiet ? 0 : t * 0.09 * (s.i % 2 ? 1 : -1) * s.pace), s.i);
    }
    if (focus) { front.strokeStyle = `rgba(${CREAM}, 0.95)`; front.lineWidth = 1.4; front.beginPath(); front.arc(focus.x, focus.y, Math.max(6, focus.d * 0.5 * 1.45 + 3), 0, 7); front.stroke(); }
  }

  // ---------------------------------------------------------------- loop: only while it is on screen, and slower when idle
  function frame(now) {
    raf = 0;
    if (!night) return;
    if (!still) still = !drawScenery(now);
    if (!still || busy || point || tick++ % 3 === 0) drawLife(now);
    if (!calm() || !still || busy) wake();
  }
  function wake() { if (visible) raf ||= requestAnimationFrame(frame); }
  const seen = new IntersectionObserver(([e]) => { visible = e.isIntersecting; if (visible) wake(); });
  seen.observe(live);
  /** Something else has to be drawn. Out of sight that happens at once, so that it is right when it comes into view. */
  const stir = () => { busy = true; if (visible) wake(); else if (night) drawLife(performance.now()); };

  return {
    show,
    /** What the pointer is at: { i (a day), x, y, inRows } or { house }, or null. */
    aim(next) { point = next; stir(); },
    /** The day whose card is open: { i }, or null. */
    pick(next) { picked = next; stir(); },
    end() { seen.disconnect(); clearTimeout(later); cancelAnimationFrame(raf); release(coming); release(shown); sheet?.release(); homes?.release(); night = coming = shown = null; },
  };
}
