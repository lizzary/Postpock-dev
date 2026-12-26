// The kinds of files, in the order the statistics always show them in. Neighbours in it have colours that can be told
// apart with every kind of colour vision (see --kind-… in tokens.css), so the order is not up for sorting.
import { useEffect, useState } from 'react';
import { useSettings } from '../../../bridge/index.js';

export const KINDS = ['archive', 'video', 'image', 'project', 'audio', 'document', 'other'];
export const kindColour = (kind) => `var(--kind-${kind})`;

/** What can be measured of a part: the room it takes, or how many files or posts it has. */
export const MEASURES = ['bytes', 'files', 'posts'];
/** A part by kind of file: [{ kind, value }]. Posts count for the kind that takes up most of them. */
export const byKind = (part, measure) => KINDS.map((kind) => ({ kind, value: part.kinds[kind]?.[measure] ?? 0 })).filter((x) => x.value > 0);

function read() {
  const css = getComputedStyle(document.documentElement), of = (name) => css.getPropertyValue(name).trim();
  return { ...Object.fromEntries(KINDS.map((k) => [k, of(`--kind-${k}`)])), paper: of('--bg'), panel: of('--line-2'), shade: of('--shade'), dusk: Number(of('--dusk')) };
}
/** The colours of the theme for what is painted: { [kind], paper, panel, shade, dusk }. */
export function useColours() {
  const { theme } = useSettings();
  const [colours, setColours] = useState(read);
  // after the theme has been put on the page
  useEffect(() => { const next = read(); setColours((cur) => (Object.keys(next).some((k) => cur[k] !== next[k]) ? next : cur)); }, [theme]);
  return colours;
}
