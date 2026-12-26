// Stand-ins for the index models: how close a query is to a text, or to what a picture shows, and an uploaded picture to
// the pictures of the library. The Go service compares vectors; here shared letters, related words and colours do the job.
import { norm } from '../domain/search.js';
import { KIN, TITLES } from './content.js';
import { PALETTES } from './art.js';

// ------------------------------------------------------------------ text
const CJK = /[\u3040-\u30ff\u3400-\u9fff]/;
/** Pieces of a text: three letters at a time for Latin words, characters and their pairs for CJK. */
function pieces(text) {
  const out = new Set();
  for (const word of norm(text).split(/[^\p{L}\p{N}]+/u)) {
    if (!word) continue;
    if (CJK.test(word)) { for (let i = 0; i < word.length; i++) { out.add(word[i]); if (i) out.add(word.slice(i - 1, i + 1)); } continue; }
    const w = ` ${word} `;
    for (let i = 0; i + 3 <= w.length; i++) out.add(w.slice(i, i + 3));
  }
  return out;
}
const kept = new Map();
const piecesOf = (text) => { let p = kept.get(text); if (!p) kept.set(text, p = pieces(text)); return p; };

/** → (text) => 0…1: how much of the query is found in it. */
export function closenessTo(query) {
  const q = pieces(query), seen = new Map();
  return (text) => {
    if (!q.size || !text) return 0;
    if (!seen.has(text)) { const p = piecesOf(text); let n = 0; for (const x of q) if (p.has(x)) n++; seen.set(text, n / q.size); }
    return seen.get(text);
  };
}

/** What a title is about, in every language and in related words, so that a query finds it whatever it is written in. */
export function meaningOf(title, lang) {
  const topic = TITLES.find((x) => title.startsWith(x[lang]));
  return topic ? `${topic.zh} ${topic.ja} ${topic.en} ${KIN[topic.slug] ?? ''}` : title;
}

// ------------------------------------------------------------------ pictures
/** What there is to see in a picture, by its motif (see STYLES in art.js), in words that somebody may look for. */
const SEEN = {
  hills: 'hills mountains landscape birds sun 山 丘陵 风景 太阳 鸟 丘 風景 太陽 鳥', moonlit: 'moon night sky stars moonlight 月亮 夜晚 星空 夜空 月光 月 夜 星',
  sea: 'sea ocean island horizon water sunset 大海 海边 水面 日落 岛 海 水平線 島 夕日', botanic: 'flowers plants leaves blossom 花 花朵 植物 叶子 草花 葉',
  bauhaus: 'shapes geometry circles abstract pattern 几何 图形 圆形 抽象 图案 幾何 図形 円 模様', waves: 'waves pattern 波浪 海浪 花纹 波 模様',
  town: 'city town buildings windows night moon 城市 街道 楼房 窗户 夜景 月亮 街 ビル 窓 夜 月',
};
/** → (file) => 0…1: how well the words describe what is to be seen in a picture of the library. */
export function describedBy(query) {
  const near = closenessTo(query);
  return (file) => near(SEEN[file.motif]);
}

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const TONES = new Map(Object.entries(PALETTES).map(([name, p]) => [name, [...p.sky, ...p.layers, p.paper].map(rgb)]));
const far = (a, b) => Math.hypot((a[0] - b[0]) * 0.55, (a[1] - b[1]) * 0.75, (a[2] - b[2]) * 0.4);
const nearest = (c, list) => Math.min(...list.map((x) => far(c, x)));

/** The main colours of a picture, as [r, g, b] with the share of the picture each one covers. */
async function coloursOf(url) {
  const img = new Image();
  img.src = url;
  await img.decode();
  const n = 32, canvas = Object.assign(document.createElement('canvas'), { width: n, height: n });
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(img, 0, 0, n, n);
  const { data } = ctx.getImageData(0, 0, n, n), bins = new Map();
  for (let i = 0; i < data.length; i += 4) {
    if (data[i + 3] < 128) continue;
    const key = `${data[i] >> 5},${data[i + 1] >> 5},${data[i + 2] >> 5}`, b = bins.get(key) ?? [0, 0, 0, 0];
    b[0] += data[i]; b[1] += data[i + 1]; b[2] += data[i + 2]; b[3]++;
    bins.set(key, b);
  }
  const top = [...bins.values()].sort((a, b) => b[3] - a[3]).slice(0, 7), all = top.reduce((s, b) => s + b[3], 0) || 1;
  return top.map((b) => ({ colour: [b[0] / b[3], b[1] / b[3], b[2] / b[3]], share: b[3] / all }));
}
const measured = new Map();
const coloursIn = (url) => { if (!measured.has(url)) measured.set(url, coloursOf(url).catch(() => null)); return measured.get(url); };

/** → async (file) => 0…1: how much a picture of the library looks like the one at `url`; null when that one is unreadable. */
export async function likenessTo(url) {
  const mine = await coloursIn(url);
  if (!mine) return null;
  const byTone = new Map([...TONES].map(([name, list]) => [name, 1 - Math.min(1, mine.reduce((s, m) => s + m.share * nearest(m.colour, list), 0) / 70)]));
  return async (file) => {
    if (file.tone) return byTone.get(file.tone) ?? 0;
    const other = file.url && await coloursIn(file.url);         // a picture somebody added by hand
    if (!other) return 0;
    const list = other.map((o) => o.colour);
    return 1 - Math.min(1, mine.reduce((s, m) => s + m.share * nearest(m.colour, list), 0) / 70);
  };
}
