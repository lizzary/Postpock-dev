// The picture under the map of fields. It starts as a wash of plain colours, and each field is painted over as soon as
// its picture is ready. When the measure changes, the fields grow and shrink into their new places; when another scope
// opens, the view flies down to the piece of land that was chosen, or back up from it.
// In front of every field, in a frame as large as the field, hangs the cover of what it stands for, like a sliding
// door. Behind the closed doors the fields are there all the time: pointing at one opens it a crack, and to show the
// kinds of files all of them slide into the side of their frames, one after the other across the map.
import { density, order } from '../../art/land/studio.js';
import { EDGE, divide, stripShape } from '../../art/land/strips.js';
import { calm, clamp01, easeInOut, easeOut, mix } from '../../lib/motion.js';
import { cover } from './covers.js';

const MOVE_MS = 640;                   // fields finding their new places; the same in FieldMap.module.css
const FLY_MS = 760, PAINT_MS = 460, WASH_MS = 320, HUSH_MS = 260, GUST_MS = 2100;
const DOOR_MS = 680, WAVE_MS = 460, SHOW_MS = 260;                     // one door; from the first to the last of them; a cover that has been loaded
const DEEP = 12;                       // px a field lies further along while its door is closed: it is further away
const DONE = -1e9;                     // a moment so long ago that whatever began then is over

const mixRect = (a, b, t) => ({ x: mix(a.x, b.x, t), y: mix(a.y, b.y, t), w: mix(a.w, b.w, t), h: mix(a.h, b.h, t) });
const since = (start, now, ms) => clamp01((now - start) / ms);

/** What is to be painted for a field: a job for the studio (see land.worker.js). */
function draft({ w, h, seed, strips }, colours) {
  const total = strips.reduce((sum, x) => sum + x.value, 0);
  return {
    type: 'field', S: density(), w: Math.round(w * 2) / 2, h: Math.round(h * 2) / 2, seed, dusk: colours.dusk,
    strips: strips.map((x) => ({ kind: x.kind, value: Math.round((x.value / total) * 1e4) })), colours: Object.fromEntries(strips.map(({ kind }) => [kind, colours[kind]])),
  };
}
const near = (a, b, share) => Math.abs(a - b) <= share * b;
/** Would the picture painted for one job do for another? While a sync goes on, every field changes by a hair again and again. */
const alike = (a, b) => a.S === b.S && a.seed === b.seed && near(a.w, b.w, 0.02) && near(a.h, b.h, 0.02) && a.strips.length === b.strips.length
  && a.strips.every((x, i) => x.kind === b.strips[i].kind && a.colours[x.kind] === b.colours[x.kind] && Math.abs(x.value - b.strips[i].value) < 100);

/** How several covers share a field: a sheet of pictures of the same size, as many as there is room for, without gaps. */
function sheetOf(n, w, h) {
  const most = Math.max(1, Math.min(n, Math.floor((w * h) / 1900))), cols = Math.min(most, Math.max(1, Math.round(Math.sqrt((most * w) / (h * 1.3)))));
  return { cols, rows: Math.max(1, Math.floor(most / cols)) };
}

/**
 * One field on the map, and the door in front of it. coats: the pictures it is drawn with, the newest on top; a field that changes its shape goes on
 * with the coat it had until the new one covers it.
 */
class Field {
  constructor(field, colours, before, now, wake, opened) {
    const old = before?.coats.at(-1), fresh = draft(field, colours), job = before && alike(before.job, fresh) ? before.job : fresh;
    const picture = order(JSON.stringify(job), job, 2);
    Object.assign(this, { field, job, plan: divide(field), from: before?.at(now) ?? field, moved: before ? now : DONE, born: before ? DONE : now, coming: { picture, w: job.w, h: job.h, start: DONE }, coats: old ? [old] : [] });
    const { length } = field.covers;
    this.door = before?.door ?? { from: +opened, to: +opened, start: DONE };
    this.crack = before?.crack ?? { now: 0, to: 0 };           // px it stands open under the pointer
    this.sheet = sheetOf(length, field.w, field.h);
    this.covers = field.covers.slice(0, this.sheet.cols * this.sheet.rows).map((src) => cover(src, length > 1 ? 180 : 640, wake));
    if (picture.picture) this.cover(old && old.picture.picture !== picture.picture ? now : DONE);
    else picture.ready.then(() => { if (this.coming) { this.cover(performance.now()); wake(); } }, () => { /* the wash stays */ });
  }
  cover(start) { this.coats.push({ ...this.coming, start }); this.coming = null; }
  /** Where it is: on its way to its place, or there. */
  at(now) { return mixRect(this.from, this.field, calm() ? 1 : easeInOut(since(this.moved, now, MOVE_MS))); }
  /** How far its door is open, 0–1. */
  open(now) { const { from, to, start } = this.door; return mix(from, to, easeInOut(since(start, now, DOOR_MS))); }
  /** Let go of its pictures, except for the coat that its next shape goes on with. */
  end(next) {
    this.coming?.picture.release();
    this.coming = null;
    for (const coat of this.coats) if (coat !== next?.coats[0]) coat.picture.release();
  }
  /** Coats that are fully covered are not needed any more. */
  strip() { for (const coat of this.coats.splice(0, this.coats.length - 1)) coat.picture.release(); }
}
const endAll = (view) => { for (const f of view?.fields.values() ?? []) f.end(); };

export function createFieldStage(canvas) {
  const ctx = canvas.getContext('2d');
  let view = null;                     // { plan, colours, fields: Map(key → Field) }
  let flight = null;                   // { other (the view that is left), land, down, start }
  let hush = { kind: null, last: null, from: 0, start: DONE };          // the kind of file that stays while the others fade
  let gust = null;                     // { key, y (where in the field it starts), start }
  let opened = false;                  // are the doors open, or on their way there?
  let raf = 0, size = { w: 0, h: 0, dpr: 0 };
  const wake = () => { raf ||= requestAnimationFrame(frame); };

  /**
   * Show a plan. how: 'morph' (the same scope: the fields find their new places), 'down' (into `land`, a rectangle of
   * the view before), 'up' (out of `land`, a rectangle of this one) or 'cut'
   */
  function show(plan, { colours, how = 'cut', land }) {
    const now = performance.now(), before = view, morph = how === 'morph' && before;
    view = { plan, colours, fields: new Map() };
    for (const f of plan.blocks.flatMap((b) => b.fields)) view.fields.set(f.key, new Field(f, colours, morph ? before.fields.get(f.key) : null, now, wake, opened));
    // newer numbers for the same scope leave a flight that is under way alone
    if (morph) for (const [key, f] of before.fields) f.end(view.fields.get(key));
    else {
      endAll(flight?.other);
      flight = before && land && how !== 'cut' && !calm() ? { other: before, land, down: how === 'down', start: now } : null;
      if (!flight) endAll(before);
    }

    const dpr = density();
    if (size.w === plan.w && size.h === plan.h && size.dpr === dpr) { wake(); return; }
    size = { w: plan.w, h: plan.h, dpr };
    canvas.width = Math.round(plan.w * dpr); canvas.height = Math.round(plan.h * dpr);
    cancelAnimationFrame(raf);
    frame();                           // at once: another size empties the canvas
  }

  const loudness = (now) => mix(hush.from, hush.kind ? 1 : 0, easeOut(since(hush.start, now, HUSH_MS)));

  function trace(points) { ctx.beginPath(); points.forEach(([x, y], i) => (i ? ctx.lineTo(x, y) : ctx.moveTo(x, y))); ctx.closePath(); }
  /** Draw in the units of a field that is at r. */
  function within(r, field, alpha, draw) {
    ctx.save();
    ctx.translate(r.x, r.y); ctx.scale(r.w / field.w, r.h / field.h); ctx.globalAlpha = alpha;
    draw();
    ctx.restore();
  }

  /** → is anything about it still changing? */
  function drawField(f, v, now, quiet) {
    const { colours } = v, { crack } = f, r = f.at(now), open = f.open(now), wide = f.plan.wide, length = wide ? r.w : r.h, alpha = ctx.globalAlpha;
    crack.now = calm() || Math.abs(crack.to - crack.now) < 0.3 ? crack.to : crack.now + (crack.to - crack.now) * 0.2;
    const gap = Math.max(open * length, Math.min(crack.now, length)), closed = gap < 0.3, last = f.coats.at(-1);
    let moving = since(f.door.start, now, DOOR_MS) < 1 || crack.now !== crack.to || now - f.moved < MOVE_MS;
    if (open >= 1) return drawLand(f, r, colours, now, quiet) || moving;
    if (closed) { if (last && since(last.start, now, PAINT_MS) >= 1) f.strip(); } else {
      // the land, as much of it as the door leaves free; it lies deeper than the door, and in its shade
      ctx.save();
      ctx.beginPath();
      if (wide) ctx.rect(r.x - EDGE, r.y - EDGE, gap + EDGE, r.h + 2 * EDGE); else ctx.rect(r.x - EDGE, r.y - EDGE, r.w + 2 * EDGE, gap + EDGE);
      ctx.clip();
      const deep = (open - 1) * Math.min(DEEP, length * 0.08);
      moving = drawLand(f, { ...r, x: r.x + (wide ? deep : 0), y: r.y + (wide ? 0 : deep) }, colours, now, quiet) || moving;
      ctx.globalAlpha = alpha * (1 - open) * 0.34;
      ctx.fillStyle = '#141026';
      ctx.fillRect(r.x, r.y, r.w, r.h);
      const reach = Math.min(26, gap), shade = wide ? ctx.createLinearGradient(r.x + gap - reach, 0, r.x + gap, 0) : ctx.createLinearGradient(0, r.y + gap - reach, 0, r.y + gap);
      shade.addColorStop(0, 'rgba(20, 16, 38, 0)'); shade.addColorStop(1, 'rgba(20, 16, 38, 0.55)');
      ctx.globalAlpha = alpha; ctx.fillStyle = shade;
      ctx.fillRect(r.x, r.y, r.w, r.h);
      ctx.restore();
    }
    ctx.save();
    ctx.beginPath(); ctx.rect(r.x, r.y, r.w, r.h); ctx.clip();
    ctx.translate(r.x + (wide ? gap : 0), r.y + (wide ? 0 : gap));
    ctx.globalAlpha = alpha * easeOut(since(f.born, now, WASH_MS));
    moving = drawCovers(f, r, colours, now) || now - f.born < WASH_MS || moving;
    // the edge of the door catches the light
    if (!closed) { ctx.fillStyle = 'rgba(255, 250, 238, 0.8)'; ctx.fillRect(0, 0, wide ? 1.5 : r.w, wide ? r.h : 1.5); }
    ctx.restore();
    return moving;
  }

  /** The door itself, from 0, 0: the cover, or a sheet of several, which steps back behind the covers of single posts. */
  function drawCovers({ covers, sheet: { cols, rows } }, { w, h }, colours, now) {
    const alpha = ctx.globalAlpha, cw = w / cols, ch = h / rows, line = covers.length > 1 ? 1 : 0;
    let moving = false;
    ctx.fillStyle = colours.paper; ctx.fillRect(0, 0, w, h);
    ctx.fillStyle = colours.panel; ctx.fillRect(0, 0, w, h);
    covers.forEach(({ picture, since: ready }, i) => {
      if (!picture) return;
      const shown = since(ready, now, SHOW_MS), k = Math.max(cw / picture.width, ch / picture.height), sw = cw / k, sh = ch / k;
      if (shown < 1) moving = true;
      ctx.globalAlpha = alpha * easeOut(shown);
      ctx.drawImage(picture, (picture.width - sw) / 2, (picture.height - sh) / 2, sw, sh, (i % cols) * cw, Math.floor(i / cols) * ch, cw - line, ch - line);
    });
    if (covers.length > 1) { ctx.globalAlpha = alpha * 0.36; ctx.fillStyle = colours.paper; ctx.fillRect(0, 0, w, h); }
    ctx.globalAlpha = alpha;
    return moving;
  }

  /** The land at r. → is anything about it still changing? */
  function drawLand(f, r, colours, now, quiet) {
    const { field, plan } = f, alpha = ctx.globalAlpha, top = f.coats.at(-1);
    const covered = top ? easeOut(since(top.start, now, PAINT_MS)) : 0, there = easeOut(since(f.born, now, WASH_MS));
    if (covered < 1 && f.coats.length < 2) within(r, field, alpha * there * 0.62, () => field.strips.forEach((x, i) => { ctx.fillStyle = colours[x.kind]; trace(stripShape(plan, i)); ctx.fill(); }));
    for (const coat of f.coats) {
      const bitmap = coat.picture.picture, kx = r.w / coat.w, ky = r.h / coat.h;
      const box = [r.x - EDGE * kx, r.y - EDGE * ky, (coat.w + 2 * EDGE) * kx, (coat.h + 2 * EDGE) * ky];
      ctx.globalAlpha = alpha * (coat === top ? covered : 1);
      if (gust?.key === field.key && !quiet) sway(bitmap, box, now); else ctx.drawImage(bitmap, ...box);
    }
    ctx.globalAlpha = alpha;
    if (covered >= 1) f.strip();
    if (quiet > 0) within(r, field, alpha * quiet, () => field.strips.forEach((x, i) => {
      if (x.kind === (hush.kind ?? hush.last)) return;
      // as far over the edge of the field as strokes reach, but not over the strips beside it
      const out = (n, end) => (n <= 0.01 ? -EDGE - 1 : n >= end - 0.01 ? end + EDGE + 1 : n);
      ctx.fillStyle = colours.paper;
      trace(stripShape(plan, i).map(([px, py]) => [out(px, field.w), out(py, field.h)]));
      ctx.fill();
    }));
    return (!!top && covered < 1) || there < 1;
  }

  /** A gust of wind goes through a field: it is drawn in thin slices, each pushed aside as the wave comes by. */
  function sway(bitmap, [x, y, w, h], now) {
    const t = (now - gust.start) / 1000, force = 2.6 * Math.exp(-t * 1.9) * clamp01(t * 9), slice = Math.round(3 * size.dpr);
    for (let from = 0; from < bitmap.height; from += slice) {
      const rows = Math.min(slice, bitmap.height - from), at = (from / bitmap.height) * h;
      ctx.drawImage(bitmap, 0, from, bitmap.width, rows, x + force * Math.sin(t * 9 - Math.abs(at - gust.y) / 15), y + at, w, (rows / bitmap.height) * h + 0.4);
    }
  }

  function drawView(v, now, quiet) {
    let moving = false;
    for (const f of v.fields.values()) moving = drawField(f, v, now, quiet) || moving;
    return moving;
  }

  function frame() {
    raf = 0;
    if (!view) return;
    const now = performance.now(), quiet = 0.86 * loudness(now);
    if (gust && now - gust.start > GUST_MS) gust = null;
    ctx.setTransform(size.dpr, 0, 0, size.dpr, 0, 0);
    ctx.clearRect(0, 0, size.w, size.h);
    ctx.imageSmoothingQuality = 'high';
    let moving = !!gust || !!flight || now - hush.start < HUSH_MS;
    if (!flight) moving = drawView(view, now, quiet) || moving;
    else {
      const { other, land, down, start } = flight, t = since(start, now, FLY_MS), near = down ? t : 1 - t;
      const all = { x: 0, y: 0, w: size.w, h: size.h }, at = mixRect(land, all, down ? easeInOut(t) : 1 - easeInOut(t));
      // the wide view, moved so that the piece of land lies at `at`, and over it the view of what is on that land
      const layer = (v, scale, x, y, alpha) => { ctx.save(); ctx.translate(x, y); ctx.scale(...scale); ctx.globalAlpha = alpha; drawView(v, now, v === view ? quiet : 0); ctx.restore(); };
      const k = [at.w / land.w, at.h / land.h];
      layer(down ? other : view, k, at.x - land.x * k[0], at.y - land.y * k[1], 1 - easeInOut(clamp01((near - 0.45) / 0.55)));
      layer(down ? view : other, [at.w / size.w, at.h / size.h], at.x, at.y, easeInOut(clamp01((near - 0.12) / 0.6)));
      if (t >= 1) { endAll(other); flight = null; }
    }
    if (moving) wake();
  }

  return {
    show,
    /** Leave only one kind of file on the map; null brings the others back. */
    isolate(kind) {
      if (kind === hush.kind) return;
      const now = performance.now();
      hush = { kind, last: hush.kind ?? hush.last, from: loudness(now), start: calm() ? DONE : now };
      wake();
    },
    /** Open the doors, or close them, from one corner of the map to the other. They can turn back at any time. */
    reveal(open) {
      if (open === opened) return;
      const now = performance.now();
      opened = open;
      for (const v of [flight?.other, view]) for (const f of v?.fields.values() ?? []) {
        const { x, y, w, h } = f.field, along = clamp01(((x + w / 2) / v.plan.w + (y + h / 2) / v.plan.h) / 2);
        f.door = { from: f.open(now), to: +open, start: calm() ? DONE : now + (open ? along : 1 - along) * WAVE_MS };
      }
      wake();
    },
    /** The pointer is in a field, y px from its top, or in none (null): its door opens a crack, or wind goes through it. */
    point(key, y) {
      for (const f of view?.fields.values() ?? []) f.crack.to = f.field.key === key ? Math.min(30, 0.2 * Math.max(f.field.w, f.field.h)) : 0;
      if (opened && key != null && gust?.key !== key && !calm()) gust = { key, y, start: performance.now() };
      wake();
    },
    end() { cancelAnimationFrame(raf); endAll(flight?.other); endAll(view); view = flight = null; },
  };
}
