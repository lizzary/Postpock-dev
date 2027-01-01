// What differs between two versions of a post, line by line as somebody reads it.
//
// A line is what stands on a line of its own:
//   { type: 'text', text, runs, … }     a line of a paragraph, heading, quote, list or code, or the caption of a file
//   { type: 'media', media, file }      a picture, video, recording or attachment
//   { type: 'card', card }              a link card
//   { type: 'divider' }
// Blank lines are not among them, only how many of them go before a line: { gap }.

// The same as the service counts by: what only lays a text out is no content, and "…" and "..." are the same.
const LAYOUT = /[\s\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\u2800]+/gu;
const bare = (text) => text.normalize('NFKC').replace(LAYOUT, '');
const STYLES = ['bold', 'italic', 'underline', 'strike', 'code', 'size'];
const targetOf = ({ href, postId }) => (postId ? 'post:' + postId : href ?? '');
const styleOf = (run) => STYLES.map((name) => run[name] || '').join();

function flatten(blocks) {
  const lines = [];
  let gap = 0;
  const put = (line) => { lines.push({ ...line, gap: lines.length ? gap : 0 }); gap = 0; };
  const text = (children, { marker, ...look }) => {
    let runs = [], first = true;
    const end = () => {
      const whole = runs.map((r) => r.text).join('');
      const key = bare(whole);
      if (!key) gap++;
      else {
        // neighbours of one style are one: a platform may divide them in another way every time
        const styles = [];
        for (const r of runs) { const style = styleOf(r); if (styles.at(-1)?.[0] === style) styles.at(-1)[1] += bare(r.text); else styles.push([style, bare(r.text)]); }
        put({
          type: 'text', text: whole, runs, ...look, marker: first ? marker : undefined, key: 'text ' + key,
          look: JSON.stringify([look, styles]), links: runs.filter(targetOf).map((r) => targetOf(r)).join('\n'),
        });
        first = false;
      }
      runs = [];
    };
    for (const run of children) run.text.split('\n').forEach((part, i) => { if (i) end(); if (part) runs.push({ ...run, text: part }); });
    end();
  };
  const walk = (list, look) => {
    for (const b of list) switch (b.type) {
      case 'paragraph': text(b.children, look); break;
      case 'heading': text(b.children, { ...look, level: b.level }); break;
      case 'code': text([{ text: b.text }], { ...look, code: true }); break;
      case 'quote': walk(b.blocks, { ...look, quote: (look.quote ?? 0) + 1 }); break;
      case 'list':
        b.items.forEach((item, i) => walk(item, { ...look, list: b.ordered ? 'ordered' : 'bullets', indent: (look.indent ?? 0) + 1, marker: b.ordered ? `${b.start + i}.` : '•' }));
        break;
      case 'divider': put({ type: 'divider', key: 'divider' }); break;
      case 'linkCard': put({ type: 'card', card: b, target: targetOf(b), text: [b.title, b.description].filter(Boolean).join('\n'), key: `card ${targetOf(b)} ${bare(b.title)} ${bare(b.description)}` }); break;
      default: {
        put({ type: 'media', media: b.type, file: b.file, key: 'file ' + b.file.id });
        const caption = b.caption || (b.title !== b.file.name && b.title);
        if (caption) text([{ text: caption }], { caption: true });
      }
    }
  };
  walk(blocks, {});
  return lines;
}

// ------------------------------------------------------------------ the longest common subsequence
const CELLS = 4_000_000;         // more than this is divided first, at what is there exactly once on both sides

/** → for each of a the index of its partner in b, or -1 */
function match(a, b) {
  const to = new Int32Array(a.length).fill(-1);
  const go = (i, iEnd, j, jEnd) => {
    while (i < iEnd && j < jEnd && a[i] === b[j]) to[i++] = j++;
    while (i < iEnd && j < jEnd && a[iEnd - 1] === b[jEnd - 1]) to[--iEnd] = --jEnd;
    const n = iEnd - i, m = jEnd - j;
    if (!n || !m) return;
    if (n * m > CELLS) {
      for (const [x, y] of anchors(a, b, i, iEnd, j, jEnd)) { go(i, x, j, y); to[x] = y; i = x + 1; j = y + 1; }
      if (n * m > (iEnd - i) * (jEnd - j)) go(i, iEnd, j, jEnd);
      return;
    }
    const row = m + 1, best = new Uint16Array((n + 1) * row);
    for (let x = n - 1; x >= 0; x--) {
      for (let y = m - 1; y >= 0; y--) best[x * row + y] = a[i + x] === b[j + y] ? best[(x + 1) * row + y + 1] + 1 : Math.max(best[(x + 1) * row + y], best[x * row + y + 1]);
    }
    for (let x = 0, y = 0; x < n && y < m;) {
      if (a[i + x] === b[j + y]) to[i + x++] = j + y++;
      else if (best[(x + 1) * row + y] >= best[x * row + y + 1]) x++;
      else y++;
    }
  };
  go(0, a.length, 0, b.length);
  return to;
}

/** What is there exactly once on both sides, as far as it is in the same order: the longest increasing run of partners. */
function anchors(a, b, i, iEnd, j, jEnd) {
  const places = (list, from, end) => {
    const at = new Map();
    for (let k = from; k < end; k++) at.set(list[k], at.has(list[k]) ? -1 : k);
    return at;
  };
  const inB = places(b, j, jEnd), ends = [];      // ends[n]: the last of the best run of n + 1
  for (const [key, x] of places(a, i, iEnd)) {
    const y = inB.get(key) ?? -1;
    if (x < 0 || y < 0) continue;
    let low = 0, high = ends.length;
    while (low < high) { const mid = (low + high) >> 1; if (ends[mid].y < y) low = mid + 1; else high = mid; }
    ends[low] = { x, y, before: ends[low - 1] };
  }
  const run = [];
  for (let e = ends.at(-1); e; e = e.before) run.push([e.x, e.y]);
  return run.reverse();
}

// ------------------------------------------------------------------ within a line
const MEANS = /[\p{L}\p{N}]/u;

/** lang: that of the posts, for where words end */
function comparing(lang) {
  let segmenter;
  try { segmenter = new Intl.Segmenter(lang || undefined, { granularity: 'word' }); } catch { segmenter = new Intl.Segmenter(undefined, { granularity: 'word' }); }
  const cache = new Map();
  const wordsOf = (text) => {
    if (!cache.has(text)) cache.set(text, [...segmenter.segment(text)].map((w) => w.segment));
    return cache.get(text);
  };

  /** 0 to 1: how much of both texts is the same, wherever it stands */
  function likeness(one, other) {
    const left = new Map();
    let total = 0, shared = 0;
    for (const w of wordsOf(one)) { const size = bare(w).length; total += size; if (size) left.set(w, (left.get(w) ?? 0) + 1); }
    for (const w of wordsOf(other)) {
      const size = bare(w).length, n = left.get(w);
      total += size;
      if (n) { shared += size; left.set(w, n - 1); }
    }
    return total ? (2 * shared) / total : 0;
  }

  /** → { before, after }: which parts differ, as [[from, to], …]. Null when that is more or less everything. */
  function differing(one, other) {
    const a = wordsOf(one), b = wordsOf(other), blank = (w) => (bare(w) ? w : ' ');
    const to = match(a.map(blank), b.map(blank)), stays = new Uint8Array(b.length);
    for (const y of to) if (y >= 0) stays[y] = 1;
    // a space or a comma that two changes have between them is no reason to stop in between
    for (let x = 0; x < a.length; x++) {
      if (to[x] < 0) continue;
      let end = x + 1;
      while (end < a.length && to[end] === to[end - 1] + 1) end++;
      const y = to[x], yEnd = to[end - 1] + 1, island = bare(a.slice(x, end).join(''));
      const changedBefore = (x > 0 && to[x - 1] < 0) || (y > 0 && !stays[y - 1]), changedAfter = (end < a.length && to[end] < 0) || (yEnd < b.length && !stays[yEnd]);
      if (changedBefore && changedAfter && (!MEANS.test(island) || island.length < 2)) { to.fill(-1, x, end); stays.fill(0, y, yEnd); }
      x = end - 1;
    }
    const ranges = (words, text, changed) => {
      const out = [], from = [0];
      for (const w of words) from.push(from.at(-1) + w.length);
      for (let k = 0; k < words.length; k++) {
        if (!changed(k)) continue;
        let first = k, end = k + 1;
        while (end < words.length && changed(end)) end++;
        k = end - 1;
        // ". A sentence" that goes before a full stop is as well "A sentence.", and that is how it reads
        while (end < words.length && words[first] === words[end] && !MEANS.test(words[first])) { first++; end++; }
        const part = text.slice(from[first], from[end]);
        if (bare(part)) out.push([from[first] + part.search(/\S/), from[first] + part.trimEnd().length]);
      }
      return out;
    };
    const marks = { before: ranges(a, one, (k) => to[k] < 0), after: ranges(b, other, (k) => !stays[k]) };
    const share = (text, list) => list.reduce((n, [from, end]) => n + bare(text.slice(from, end)).length, 0) / (bare(text).length || 1);
    return Math.min(share(one, marks.before), share(other, marks.after)) > 0.72 ? null : marks;
  }
  return { likeness, differing };
}

// ------------------------------------------------------------------ the whole post
const LIKE = 0.4;                // lines that have at least this much in common are one that was changed
const PAIRS = 3600;              // more possible pairs than this are not worth a look: that part was written anew

/** Which lines of two stretches belong together though they are not the same, in order: [[index, index], …] */
function pairUp(old, now, likeness) {
  const n = old.length, m = now.length;
  if (!n || !m || n * m > PAIRS) return [];
  const row = m + 1, sum = new Float64Array((n + 1) * row), like = new Float64Array(n * m);
  for (let x = n - 1; x >= 0; x--) for (let y = m - 1; y >= 0; y--) {
    const value = likeness(old[x], now[y]);
    like[x * m + y] = value;
    sum[x * row + y] = Math.max(sum[(x + 1) * row + y], sum[x * row + y + 1], value >= LIKE ? value + sum[(x + 1) * row + y + 1] : 0);
  }
  const pairs = [];
  for (let x = 0, y = 0; x < n && y < m;) {
    const value = like[x * m + y];
    if (value >= LIKE && sum[x * row + y] === value + sum[(x + 1) * row + y + 1]) pairs.push([x++, y++]);
    else if (sum[(x + 1) * row + y] >= sum[x * row + y + 1]) x++;
    else y++;
  }
  return pairs;
}

/**
 * before, after: posts as on their page (see postBody.js). → {
 *   title, subtitle: null if they are the same, or { before, after }: what differs in them, see `marks`
 *   spacing: are there more or fewer blank lines somewhere?
 *   rows: [{ kind, before, after, … }] in reading order, with the line on either side that there is one
 * }
 * kind   same · format: only how it is laid out has changed
 *        changed: { marks: { before, after } } the parts of the text that differ, [[from, to], …], or null for all of it ·
 *                 { relinked } a link in it leads somewhere else · a file in place of another · { renamed } the same with another name
 *        removed · added · away: it has gone from here to another place · here: where that is
 */
export function diffPosts(before, after) {
  const { likeness, differing } = comparing(after.lang || before.lang);
  const old = flatten(before.blocks), now = flatten(after.blocks);
  const to = match(old.map((l) => l.key), now.map((l) => l.key));
  const taken = new Uint8Array(now.length);
  for (const y of to) if (y >= 0) taken[y] = 1;

  // what is gone from one place and there at another has moved; of a text as short as "—" that can't be said
  const gone = Map.groupBy(old.filter((l, x) => to[x] < 0 && (l.type !== 'text' || l.key.length > 10) && l.type !== 'divider'), (l) => l.key);
  const moved = new Set();
  now.forEach((line, y) => {
    const from = !taken[y] && gone.get(line.key)?.shift();
    if (from) { moved.add(from); moved.add(line); }
  });

  const alike = (a, b) => {
    if (moved.has(a) || moved.has(b) || a.type !== b.type) return 0;
    if (a.type === 'media') return a.media === b.media ? 0.5 : 0;
    if (a.type === 'card' && a.target === b.target) return 1;
    return a.type === 'divider' || !!a.code !== !!b.code ? 0 : likeness(a.text, b.text);
  };
  let spacing = false;
  const change = (a, b) => ({ kind: 'changed', before: a, after: b, ...(a.type === 'text' && { marks: differing(a.text, b.text) }) });
  const keep = (a, b) => {
    if (a.gap !== b.gap) spacing = true;
    if (a.media === 'file' && a.file.name !== b.file.name) return { kind: 'changed', before: a, after: b, renamed: true };
    if (a.type !== 'text') return { kind: 'same', before: a, after: b };
    if (a.links !== b.links) return { kind: 'changed', before: a, after: b, marks: { before: [], after: [] }, relinked: true };
    return { kind: a.look === b.look && a.text === b.text ? 'same' : 'format', before: a, after: b };
  };

  const rows = [];
  let x = 0, y = 0;
  /** What lies between two lines that are on both sides. */
  const between = (xEnd, yEnd) => {
    const left = old.slice(x, xEnd), right = now.slice(y, yEnd);
    let i = 0, j = 0;
    for (const [pi, pj] of [...pairUp(left, right, alike), [left.length, right.length]]) {
      for (; i < pi; i++) rows.push({ kind: moved.has(left[i]) ? 'away' : 'removed', before: left[i] });
      for (; j < pj; j++) rows.push({ kind: moved.has(right[j]) ? 'here' : 'added', after: right[j] });
      if (i < left.length && j < right.length) rows.push(change(left[i++], right[j++]));
    }
  };
  for (let k = 0; k < old.length; k++) {
    if (to[k] < 0) continue;
    between(k, to[k]);
    rows.push(keep(old[k], now[to[k]]));
    x = k + 1;
    y = to[k] + 1;
  }
  between(old.length, now.length);
  const field = (a = '', b = '') => (a === b ? null : differing(a, b) ?? { before: [[0, a.length]], after: [[0, b.length]] });
  return { title: field(before.title, after.title), subtitle: field(before.subtitle, after.subtitle), spacing, rows };
}
