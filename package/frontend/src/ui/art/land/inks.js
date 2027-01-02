// The paints for one colour of the page: a handful of tones around it, and lighter and darker ones for the light and
// the earth between the strokes. Worked out in OKLCH, so that every colour gets the same range of light.

const toLinear = (c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const toGamma = (c) => (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);

function toLch(hex) {
  const [r, g, b] = [1, 3, 5].map((i) => toLinear(parseInt(hex.slice(i, i + 2), 16) / 255));
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, k = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, Math.hypot(a, k), Math.atan2(k, a)];
}
function toRgb([L, C, h]) {
  const a = C * Math.cos(h), b = C * Math.sin(h);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3, m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3, s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ].map((c) => 255 * Math.min(1, Math.max(0, toGamma(Math.max(0, c)))));
}

/** hex → { base, light, dark }: lists of [r, g, b]. earth: the colour that shows in the furrows · dusk: how much deeper to paint it all */
export function inksOf(hex, earth, dusk = 0) {
  const [L, C, h] = toLch(hex), tone = (dL, kC = 1, dh = 0) => toRgb([L + dL - dusk * (dL > 0.05 ? 1.5 : 1), C * kC, h + dh]);
  return {
    base: [tone(0.01), tone(-0.03, 1.04, 0.05), tone(0.045, 0.98, -0.05), tone(-0.012, 1, 0.08)],
    light: [tone(0.13, 0.78), tone(0.175, 0.58, 0.06), tone(0.09, 0.92, -0.06)],
    dark: [tone(-0.13, 0.86, -0.08), toRgb(toLch(earth).map((x, i) => (i ? x : x - dusk)))],
  };
}

/** The same for something that shines in the night, where a dark colour would be lost: { dark, base, light }. What has no colour becomes silver. */
export function lightsOf(hex) {
  const [L0, C0, h0] = toLch(hex), grey = C0 < 0.04, L = grey ? 0.8 : Math.min(0.8, Math.max(0.68, L0)), C = grey ? 0.028 : Math.min(C0, 0.17), h = grey ? 4.5 : h0;
  const tone = (dL, kC = 1, dh = 0) => toRgb([L + dL, C * kC, h + dh]);
  return { dark: [tone(-0.16, 0.95, -0.06), tone(-0.2, 0.9, 0.05)], base: [tone(0), tone(-0.05, 1.05, 0.05), tone(0.04, 0.95, -0.05)], light: [tone(0.12, 0.75), tone(0.17, 0.55, 0.05)] };
}
