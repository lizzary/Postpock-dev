// PostPock's own icon set: 24 × 24 grid, round line work, drawn to sit with the rounded type.
// Use <Icon name="search" /> — size follows font-size unless `size` is given; colour follows currentColor.

const f = (n) => n.toFixed(2);

/** The sync mark: a turning spiral (the sky of the home page) with an arrowhead on its outer arm. */
function spiral() {
  const T = 2.55 * Math.PI, r0 = 1.3, r1 = 7.9, a0 = Math.PI * 0.62, pts = [];
  for (let i = 0; i <= 72; i++) {
    const t = (i / 72) * T, r = r0 + (r1 - r0) * Math.pow(t / T, 0.92), a = a0 + t;
    pts.push([12 + r * Math.cos(a), 12 + r * Math.sin(a)]);
  }
  const [x, y] = pts[pts.length - 1], [px, py] = pts[pts.length - 4];
  const ang = Math.atan2(y - py, x - px), h = 3.4;
  const w1 = [x - h * Math.cos(ang - 0.62), y - h * Math.sin(ang - 0.62)], w2 = [x - h * Math.cos(ang + 0.62), y - h * Math.sin(ang + 0.62)];
  return `<path d="M${pts.map((p) => `${f(p[0])} ${f(p[1])}`).join('L')}"/><path d="M${f(w1[0])} ${f(w1[1])}L${f(x)} ${f(y)}L${f(w2[0])} ${f(w2[1])}"/>`;
}

/** A soft eight-tooth gear. */
function gear() {
  const n = 8, R = 9.2, r = 7.1, d = [];
  for (let k = 0; k < n; k++) {
    const c = (k / n) * Math.PI * 2 - Math.PI / 2;
    const p = (a, rad) => `${f(12 + rad * Math.cos(a))} ${f(12 + rad * Math.sin(a))}`;
    d.push(`${k ? 'L' : 'M'}${p(c - 0.3, r)}L${p(c - 0.17, R)}L${p(c + 0.17, R)}L${p(c + 0.3, r)}A${r} ${r} 0 0 1 ${p(c + (Math.PI * 2) / n - 0.3, r)}`);
  }
  return `<path d="${d.join('')}Z"/><circle cx="12" cy="12" r="2.9"/>`;
}

const I = {
  search: '<circle cx="11" cy="11" r="6.4"/><path d="m15.8 15.8 4.4 4.4"/>',
  sync: spiral(),
  refresh: '<path d="M19.4 9.2A7.6 7.6 0 0 0 5.3 8.1"/><path d="M4.6 14.8a7.6 7.6 0 0 0 14.1 1.1"/><path d="M19.6 4.6v4.8h-4.8"/><path d="M4.4 19.4v-4.8h4.8"/>',
  export: '<path d="M10 4.5H6.5a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V14"/><path d="M14 4.5h5.5V10"/><path d="m19.5 4.5-8 8"/>',
  download: '<path d="M12 4v11.2"/><path d="m7.6 11 4.4 4.4 4.4-4.4"/><path d="M4.5 15.5v2.5a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-2.5"/>',
  upload: '<path d="M12 15.5V4.3"/><path d="m7.6 8.6 4.4-4.4 4.4 4.4"/><path d="M4.5 15.5v2.5a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-2.5"/>',
  tasks: '<path d="M9.5 6.5h10"/><path d="M9.5 12h10"/><path d="M9.5 17.5h6"/><circle cx="5" cy="6.5" r="1.1" fill="currentColor"/><circle cx="5" cy="12" r="1.1" fill="currentColor"/><circle cx="5" cy="17.5" r="1.1" fill="currentColor"/>',
  plug: '<path d="M9 3.6v4.2"/><path d="M15 3.6v4.2"/><path d="M6.8 7.8h10.4v3.4a5.2 5.2 0 0 1-10.4 0Z"/><path d="M12 16.4v4"/>',
  settings: gear(),
  sliders: '<path d="M4 7h8.5"/><path d="M16.5 7H20"/><circle cx="14.5" cy="7" r="2"/><path d="M4 17h3.5"/><path d="M11.5 17H20"/><circle cx="9.5" cy="17" r="2"/>',
  plus: '<path d="M12 5v14"/><path d="M5 12h14"/>',
  minus: '<path d="M5 12h14"/>',
  close: '<path d="m6.5 6.5 11 11"/><path d="m17.5 6.5-11 11"/>',
  check: '<path d="m5 12.6 4.4 4.4L19 7.4"/>',
  'chevron-left': '<path d="m14.5 6-6 6 6 6"/>',
  'chevron-right': '<path d="m9.5 6 6 6-6 6"/>',
  'chevron-down': '<path d="m6 9.5 6 6 6-6"/>',
  'chevron-up': '<path d="m6 14.5 6-6 6 6"/>',
  'arrow-left': '<path d="M19 12H5.5"/><path d="m11 6-6 6 6 6"/>',
  'arrow-right': '<path d="M5 12h13.5"/><path d="m13 6 6 6-6 6"/>',
  'arrow-up-right': '<path d="M7 17 17 7"/><path d="M8.5 7H17v8.5"/>',
  edit: '<path d="M4.4 19.6 5.3 15 15.6 4.7a2.1 2.1 0 0 1 3 0l.7.7a2.1 2.1 0 0 1 0 3L9 18.7Z"/><path d="m13.6 6.7 3.7 3.7"/>',
  brush: '<path d="M19.6 4.4c-2.6 1.4-6.3 4.6-8.3 7l2 2c2.4-2 5.6-5.7 7-8.3a.5.5 0 0 0-.7-.7Z"/><path d="M11.3 11.4c-2 .2-3.3 1.4-3.6 3.4-.2 1.6-1.2 2.8-3.2 3.4 3.9 1.6 7.6.5 8.6-3.1Z"/>',
  image: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><circle cx="15.3" cy="9.3" r="1.6"/><path d="m3.8 16.6 4.6-4.6a1.4 1.4 0 0 1 2 0l5.2 5.2"/><path d="m13.4 15 1.6-1.6a1.4 1.4 0 0 1 2 0l3.2 3.2"/>',
  video: '<rect x="3.5" y="5" width="17" height="14" rx="2.2"/><path d="M10.4 9.3v5.4a.5.5 0 0 0 .8.4l4-2.7a.5.5 0 0 0 0-.8l-4-2.7a.5.5 0 0 0-.8.4Z"/>',
  audio: '<path d="M4 10.5v3"/><path d="M8 7.5v9"/><path d="M12 4.5v15"/><path d="M16 8.5v7"/><path d="M20 11v2"/>',
  file: '<path d="M13.5 3.5H7.2a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h9.6a2 2 0 0 0 2-2V8.8Z"/><path d="M13.5 3.5v5.3h5.3"/>',
  page: '<path d="M13.5 3.5H7.2a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h9.6a2 2 0 0 0 2-2V8.8Z"/><path d="M13.5 3.5v5.3h5.3"/><path d="M8.6 12.8h6.8"/><path d="M8.6 16.4h4.4"/>',
  archive: '<rect x="3.5" y="4.5" width="17" height="4.5" rx="1.4"/><path d="M5 9v8.5a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9"/><path d="M10 13h4"/>',
  link: '<path d="M10.2 13.8a4 4 0 0 0 5.6 0l2.9-2.9a4 4 0 0 0-5.6-5.6l-1 1"/><path d="M13.8 10.2a4 4 0 0 0-5.6 0l-2.9 2.9a4 4 0 0 0 5.6 5.6l1-1"/>',
  'link-card': '<rect x="3.5" y="5" width="17" height="14" rx="2.2"/><rect x="6.5" y="8" width="5" height="8" rx="1"/><path d="M14.5 9.5h3"/><path d="M14.5 12.5h3"/><path d="M14.5 15.5h2"/>',
  text: '<path d="M5 6.5h14"/><path d="M5 11h14"/><path d="M5 15.5h9"/>',
  folder: '<path d="M3.5 7.4a2 2 0 0 1 2-2h3.6a1.6 1.6 0 0 1 1.2.5l1.4 1.5h6.8a2 2 0 0 1 2 2v8.2a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2Z"/>',
  'folder-open': '<path d="M4.4 18.5 3.5 8.3a1.9 1.9 0 0 1 1.9-2h3.7a1.6 1.6 0 0 1 1.2.5l1.4 1.5h6.2a2 2 0 0 1 2 2v.7"/><path d="M4.4 18.5h13.4a1.8 1.8 0 0 0 1.7-1.3l1.5-5a1.4 1.4 0 0 0-1.4-1.8H8.3a1.8 1.8 0 0 0-1.7 1.3Z"/>',
  calendar: '<rect x="3.5" y="5" width="17" height="15" rx="2.2"/><path d="M3.5 10h17"/><path d="M8 3.5v3"/><path d="M16 3.5v3"/>',
  clock: '<circle cx="12" cy="12" r="8.3"/><path d="M12 7.6V12l2.9 1.8"/>',
  history: '<path d="M4.6 12a7.6 7.6 0 1 0 2.3-5.4"/><path d="M4.4 4.6v3.6H8"/><path d="M12 8.2V12l2.6 1.6"/>',
  dice: '<rect x="4.5" y="4.5" width="15" height="15" rx="3"/><circle cx="9" cy="9" r="1.1" fill="currentColor"/><circle cx="15" cy="9" r="1.1" fill="currentColor"/><circle cx="12" cy="12" r="1.1" fill="currentColor"/><circle cx="9" cy="15" r="1.1" fill="currentColor"/><circle cx="15" cy="15" r="1.1" fill="currentColor"/>',
  shuffle: '<path d="M4 7.5h2.8a4 4 0 0 1 3.3 1.8l3.8 5.4a4 4 0 0 0 3.3 1.8H20"/><path d="M4 16.5h2.8a4 4 0 0 0 3.3-1.8l.4-.6"/><path d="M13.5 9.9l.4-.6a4 4 0 0 1 3.3-1.8H20"/><path d="m17.6 5.1 2.4 2.4-2.4 2.4"/><path d="m17.6 14.1 2.4 2.4-2.4 2.4"/>',
  sparkle: '<path d="M12 3.6c.5 4.3 3.1 7 7.4 7.4-4.3.5-6.9 3.1-7.4 7.4-.5-4.3-3.1-6.9-7.4-7.4 4.3-.4 6.9-3.1 7.4-7.4Z"/><path d="M18.5 16.5v3.4"/><path d="M16.8 18.2h3.4"/>',
  star: '<path d="M12 4.2 14.3 9l5.2.6-3.9 3.6 1 5.2L12 15.8l-4.6 2.6 1-5.2-3.9-3.6 5.2-.6Z"/>',
  moon: '<path d="M19.4 14.3A7.9 7.9 0 1 1 9.7 4.6a6.3 6.3 0 0 0 9.7 9.7Z"/>',
  sun: '<circle cx="12" cy="12" r="3.8"/><path d="M12 3.5v1.8M12 18.7v1.8M3.5 12h1.8M18.7 12h1.8M6 6l1.3 1.3M16.7 16.7 18 18M6 18l1.3-1.3M16.7 7.3 18 6"/>',
  globe: '<circle cx="12" cy="12" r="8.3"/><path d="M3.8 12h16.4"/><path d="M12 3.7c2.2 2.3 3.3 5 3.3 8.3s-1.1 6-3.3 8.3c-2.2-2.3-3.3-5-3.3-8.3s1.1-6 3.3-8.3Z"/>',
  language: '<path d="M4 6h8"/><path d="M8 4v2"/><path d="M10.3 6c-.6 3.4-2.6 6-5.8 7.6"/><path d="M5.8 9.2c1 1.8 2.6 3.2 4.6 4"/><path d="m12.6 20 3.4-8.4 3.4 8.4"/><path d="M13.7 17.4h4.6"/>',
  /* a database, in three equal parts; the disk it is stored on */
  database: '<ellipse cx="12" cy="6.4" rx="7" ry="2.7"/><path d="M5 6.4v11.2c0 1.5 3.1 2.7 7 2.7s7-1.2 7-2.7V6.4"/><path d="M5 12c0 1.5 3.1 2.7 7 2.7s7-1.2 7-2.7"/>',
  drive: '<path d="M3.8 13.6 6 6.9a2 2 0 0 1 1.9-1.4h8.2A2 2 0 0 1 18 6.9l2.2 6.7"/><rect x="3.6" y="13.4" width="16.8" height="5.6" rx="1.7"/><path d="M12.6 16.2h.01M16.4 16.2h.01" stroke-width="2"/>',
  layers: '<path d="m12 4 8 4.2-8 4.2-8-4.2Z"/><path d="m4 12.2 8 4.2 8-4.2"/><path d="m4 16.2 8 4.2 8-4.2"/>',
  hash: '<path d="M9.5 4.5 8 19.5"/><path d="m16 4.5-1.5 15"/><path d="M5 9h14.5"/><path d="M4.5 15H19"/>',
  user: '<circle cx="12" cy="8.6" r="3.6"/><path d="M5 19.6a7 7 0 0 1 14 0"/>',
  'user-plus': '<circle cx="10" cy="8.6" r="3.6"/><path d="M3.5 19.6a6.5 6.5 0 0 1 11.7-3.9"/><path d="M18 13.5v6"/><path d="M15 16.5h6"/>',
  'user-minus': '<circle cx="10" cy="8.6" r="3.6"/><path d="M3.5 19.6a6.5 6.5 0 0 1 11.7-3.9"/><path d="M15 16.5h6"/>',
  users: '<circle cx="9" cy="8.8" r="3.3"/><path d="M3 19.4a6 6 0 0 1 12 0"/><path d="M15.3 5.7a3.3 3.3 0 0 1 0 6.3"/><path d="M17.4 14.2a6 6 0 0 1 3.6 5.2"/>',
  'cols-1': '<rect x="4.5" y="4.5" width="15" height="6.4" rx="1.6"/><rect x="4.5" y="13.1" width="15" height="6.4" rx="1.6"/>',
  'cols-2': '<rect x="4.5" y="4.5" width="6.4" height="15" rx="1.6"/><rect x="13.1" y="4.5" width="6.4" height="15" rx="1.6"/>',
  sort: '<path d="M8 5v14"/><path d="m4.5 8.5 3.5-3.5 3.5 3.5"/><path d="M16 19V5"/><path d="m12.5 15.5 3.5 3.5 3.5-3.5"/>',
  filter: '<path d="M4.5 5.5h15l-5.8 7v5.3l-3.4 1.7v-7Z"/>',
  more: '<circle cx="6" cy="12" r="1.3" fill="currentColor"/><circle cx="12" cy="12" r="1.3" fill="currentColor"/><circle cx="18" cy="12" r="1.3" fill="currentColor"/>',
  trash: '<path d="M4.5 6.8h15"/><path d="M9.5 6.8V5.2a1.2 1.2 0 0 1 1.2-1.2h2.6a1.2 1.2 0 0 1 1.2 1.2v1.6"/><path d="m6.3 6.8.8 11.3a2 2 0 0 0 2 1.9h5.8a2 2 0 0 0 2-1.9l.8-11.3"/>',
  eye: '<path d="M3 12s3.3-6.3 9-6.3S21 12 21 12s-3.3 6.3-9 6.3S3 12 3 12Z"/><circle cx="12" cy="12" r="2.7"/>',
  info: '<circle cx="12" cy="12" r="8.3"/><path d="M12 11v5"/><circle cx="12" cy="7.9" r=".9" fill="currentColor"/>',
  alert: '<path d="M10.3 4.9 3.4 17a2 2 0 0 0 1.7 3h13.8a2 2 0 0 0 1.7-3L13.7 4.9a2 2 0 0 0-3.4 0Z"/><path d="M12 9.6v4"/><circle cx="12" cy="16.7" r=".9" fill="currentColor"/>',
  'check-circle': '<circle cx="12" cy="12" r="8.3"/><path d="m8.4 12.3 2.5 2.5 4.8-5"/>',
  'x-circle': '<circle cx="12" cy="12" r="8.3"/><path d="m9.3 9.3 5.4 5.4"/><path d="m14.7 9.3-5.4 5.4"/>',
  play: '<path d="M8 5.6v12.8a.8.8 0 0 0 1.2.7l10-6.4a.8.8 0 0 0 0-1.4l-10-6.4a.8.8 0 0 0-1.2.7Z" fill="currentColor" stroke="none"/>',
  stop: '<rect x="6.2" y="6.2" width="11.6" height="11.6" rx="1.7" fill="currentColor" stroke="none"/>',
  pause: '<rect x="6.5" y="5" width="3.6" height="14" rx="1.1" fill="currentColor" stroke="none"/><rect x="13.9" y="5" width="3.6" height="14" rx="1.1" fill="currentColor" stroke="none"/>',
  volume: '<path d="M4.5 9.6v4.8h3.2L12 18V6L7.7 9.6Z"/><path d="M15.3 9.2a4 4 0 0 1 0 5.6"/><path d="M17.8 6.8a7.4 7.4 0 0 1 0 10.4"/>',
  'volume-off': '<path d="M4.5 9.6v4.8h3.2L12 18V6L7.7 9.6Z"/><path d="m15.5 9.8 4.4 4.4"/><path d="m19.9 9.8-4.4 4.4"/>',
  expand: '<path d="M4.5 9V4.5H9"/><path d="M15 4.5h4.5V9"/><path d="M19.5 15v4.5H15"/><path d="M9 19.5H4.5V15"/>',
  'zoom-in': '<circle cx="11" cy="11" r="6.4"/><path d="m15.8 15.8 4.4 4.4"/><path d="M11 8.3v5.4"/><path d="M8.3 11h5.4"/>',
  'zoom-out': '<circle cx="11" cy="11" r="6.4"/><path d="m15.8 15.8 4.4 4.4"/><path d="M8.3 11h5.4"/>',
  grip: '<circle cx="9" cy="6.5" r="1.1" fill="currentColor"/><circle cx="15" cy="6.5" r="1.1" fill="currentColor"/><circle cx="9" cy="12" r="1.1" fill="currentColor"/><circle cx="15" cy="12" r="1.1" fill="currentColor"/><circle cx="9" cy="17.5" r="1.1" fill="currentColor"/><circle cx="15" cy="17.5" r="1.1" fill="currentColor"/>',
  copy: '<rect x="8.5" y="8.5" width="11" height="11" rx="2"/><path d="M15.5 8.5V6.4a2 2 0 0 0-2-2H6.4a2 2 0 0 0-2 2v7.1a2 2 0 0 0 2 2h2.1"/>',
  home: '<path d="M4.5 10.4 12 4.5l7.5 5.9V18a2 2 0 0 1-2 2h-3.3v-5h-4.4v5H6.5a2 2 0 0 1-2-2Z"/>',
  bag: '<path d="M5.6 8.3h12.8l-.9 10.4a2 2 0 0 1-2 1.8H8.5a2 2 0 0 1-2-1.8Z"/><path d="M9 10.5V7.4a3 3 0 0 1 6 0v3.1"/>',
  heart: '<path d="M12 19.2s-7.5-4.4-7.5-9.6A4.2 4.2 0 0 1 12 7a4.2 4.2 0 0 1 7.5 2.6c0 5.2-7.5 9.6-7.5 9.6Z"/>',
  leaf: '<path d="M5.5 18.5C5 11 9.4 5.6 19 5c.4 9.6-5 14-12.5 13.5"/><path d="M5.5 18.5 13 11"/>',
  book: '<path d="M4.5 5.5a1 1 0 0 1 1-1H10a2 2 0 0 1 2 2v13a1.6 1.6 0 0 0-1.6-1.6H5.5a1 1 0 0 1-1-1Z"/><path d="M19.5 5.5a1 1 0 0 0-1-1H14a2 2 0 0 0-2 2v13a1.6 1.6 0 0 1 1.6-1.6h4.9a1 1 0 0 0 1-1Z"/>',
  music: '<path d="M9 17.5V6.2l10-2v11"/><circle cx="6.8" cy="17.5" r="2.3"/><circle cx="16.8" cy="15.2" r="2.3"/>',
  camera: '<path d="M4 8.6a2 2 0 0 1 2-2h1.8l1.4-2h5.6l1.4 2H18a2 2 0 0 1 2 2v8.8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2Z"/><circle cx="12" cy="12.8" r="3.3"/>',
  cloud: '<path d="M7.2 18.5a4 4 0 0 1-.4-8 5.6 5.6 0 0 1 10.8 1.4 3.4 3.4 0 0 1-.6 6.6Z"/>',
  /* gone from the platform: what is here is all there is */
  'cloud-off': '<path d="M9.6 6.2a5.6 5.6 0 0 1 8 5.7 3.4 3.4 0 0 1 2.3 4.6"/><path d="M6.9 8.7a5.6 5.6 0 0 0-.1 1.8 4 4 0 0 0 .4 8h9.6"/><path d="m4.5 4.5 15 15"/>',
  palette: '<path d="M12 3.8a8.2 8.2 0 1 0 0 16.4c1.2 0 1.8-.8 1.6-1.8-.3-1.4.3-2.4 1.8-2.4h1.6a3.3 3.3 0 0 0 3.2-3.3C20.2 7.6 16.6 3.8 12 3.8Z"/><circle cx="7.8" cy="11.5" r="1.1" fill="currentColor"/><circle cx="10.4" cy="7.7" r="1.1" fill="currentColor"/><circle cx="15" cy="7.9" r="1.1" fill="currentColor"/>',
  key: '<circle cx="8" cy="15.5" r="3.6"/><path d="m10.6 13 8.4-8.4"/><path d="m16.5 7.1 2.4 2.4"/><path d="m14.2 9.4 1.8 1.8"/>',
  undo: '<path d="M9 14.5 4.5 10 9 5.5"/><path d="M4.5 10h10a5 5 0 0 1 0 10H11"/>',
  lock: '<rect x="5" y="10.5" width="14" height="9.5" rx="2"/><path d="M8 10.5V8a4 4 0 0 1 8 0v2.5"/>',
  unlock: '<rect x="5" y="10.5" width="14" height="9.5" rx="2"/><path d="M8 10.5V8a4 4 0 0 1 7.7-1.6"/>',
  pocket: '<path d="M5 6.5h14v6.8a7 7 0 0 1-14 0Z"/><path d="M5 6.5 12 11l7-4.5"/>',
  'eye-off': '<path d="M10.2 5.9a8.6 8.6 0 0 1 1.8-.2c5.7 0 9 6.3 9 6.3a15.4 15.4 0 0 1-2.3 3.1"/><path d="M15.3 15.4a8.7 8.7 0 0 1-3.3 2.9c-5.7 0-9-6.3-9-6.3a15.5 15.5 0 0 1 3.4-4"/><path d="M10.1 10.2a2.7 2.7 0 0 0 3.8 3.8"/><path d="m4.5 4.5 15 15"/>',
  /* writing: text formatting and blocks */
  bold: '<path d="M7.5 5h5.1a3.4 3.4 0 0 1 0 6.8H7.5Z"/><path d="M7.5 11.8h6a3.6 3.6 0 0 1 0 7.2h-6Z"/>',
  italic: '<path d="M10.4 5h6.6"/><path d="M7 19h6.6"/><path d="M13.9 5l-3.8 14"/>',
  underline: '<path d="M7.2 4.5v6.2a4.8 4.8 0 0 0 9.6 0V4.5"/><path d="M6 19.8h12"/>',
  strike: '<path d="M4.5 12h15"/><path d="M16.4 8.2A4 4 0 0 0 12.5 5h-1c-2.3 0-4.1 1.3-4.1 3.3 0 .8.3 1.5.8 2"/><path d="M7.2 15.7a4.1 4.1 0 0 0 4.1 3.3h1.2c2.4 0 4.2-1.3 4.2-3.4 0-.6-.1-1-.3-1.4"/>',
  code: '<path d="m8.6 7.4-4.6 4.6 4.6 4.6"/><path d="m15.4 7.4 4.6 4.6-4.6 4.6"/>',
  'clear-format': '<path d="m8.7 19.2-3.9-3.9a1.9 1.9 0 0 1 0-2.7l7.8-7.8a1.9 1.9 0 0 1 2.7 0l3.9 3.9a1.9 1.9 0 0 1 0 2.7l-7.8 7.8Z"/><path d="m8.5 8.9 6.6 6.6"/><path d="M8.7 19.2h10.8"/>',
  'text-size': '<path d="M3.2 18 8 6l4.8 12"/><path d="M4.9 13.8h6.2"/><path d="m14.6 18 3.1-7.4 3.1 7.4"/><path d="M15.7 15.4h4"/>',
  'heading-1': '<path d="M4.5 6v12"/><path d="M12 6v12"/><path d="M4.5 12H12"/><path d="m16.2 11.2 2.3-1.7V18"/>',
  'heading-2': '<path d="M4.5 6v12"/><path d="M12 6v12"/><path d="M4.5 12H12"/><path d="M15.8 11.4c.3-1.2 1.1-1.9 2.2-1.9 1.3 0 2.1.8 2.1 1.9 0 2-4.1 3.1-4.3 6.6h4.6"/>',
  'heading-3': '<path d="M4.5 6v12"/><path d="M12 6v12"/><path d="M4.5 12H12"/><path d="M15.8 10.9c.4-.9 1.2-1.4 2.1-1.4 1.3 0 2.2.8 2.2 2s-.9 1.9-2 1.9c1.3 0 2.3.9 2.3 2.3 0 1.3-1 2.3-2.4 2.3-1.1 0-2-.5-2.4-1.5"/>',
  list: '<path d="M9.5 6.5h10"/><path d="M9.5 12h10"/><path d="M9.5 17.5h10"/><circle cx="5" cy="6.5" r="1.1" fill="currentColor"/><circle cx="5" cy="12" r="1.1" fill="currentColor"/><circle cx="5" cy="17.5" r="1.1" fill="currentColor"/>',
  'list-ordered': '<path d="M10.5 6.5h9"/><path d="M10.5 12h9"/><path d="M10.5 17.5h9"/><path d="M4.4 5.4 5.8 4.4v4.5"/><path d="M4.2 14.6c.2-.8.8-1.2 1.5-1.2.8 0 1.4.5 1.4 1.2 0 1.3-2.7 2-2.8 4.2h2.9"/>',
  quote: '<path d="M10 8H6.4A1.4 1.4 0 0 0 5 9.4v2.8a1.4 1.4 0 0 0 1.4 1.4H10Z"/><path d="M10 10.5v2.7a4 4 0 0 1-3.2 3.9"/><path d="M19 8h-3.6A1.4 1.4 0 0 0 14 9.4v2.8a1.4 1.4 0 0 0 1.4 1.4H19Z"/><path d="M19 10.5v2.7a4 4 0 0 1-3.2 3.9"/>',
  'code-block': '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><path d="m9.7 9.2-2.8 2.8 2.8 2.8"/><path d="m14.3 9.2 2.8 2.8-2.8 2.8"/>',
  indent: '<path d="M4.5 6h15"/><path d="M11 12h8.5"/><path d="M4.5 18h15"/><path d="m4.5 9.4 2.8 2.6-2.8 2.6"/>',
  outdent: '<path d="M4.5 6h15"/><path d="M11 12h8.5"/><path d="M4.5 18h15"/><path d="M7.3 9.4 4.5 12l2.8 2.6"/>',
  'keyboard-down': '<rect x="3" y="4.5" width="18" height="10.5" rx="2"/><path d="M6.6 8.2h.01"/><path d="M10.2 8.2h.01"/><path d="M13.8 8.2h.01"/><path d="M17.4 8.2h.01"/><path d="M8.6 11.7h6.8"/><path d="m9.4 18.2 2.6 2.4 2.6-2.4"/>',
  divider: '<path d="M4 12h16"/><path d="M8 6.5h8"/><path d="M8 17.5h8"/>',
  unlink: '<path d="M10.2 13.8a4 4 0 0 0 4.4.9"/><path d="m16.9 12.7 1.8-1.8a4 4 0 0 0-5.6-5.6l-1 1"/><path d="M13.8 10.2a4 4 0 0 0-5.6 0l-2.9 2.9a4 4 0 0 0 5.6 5.6l1-1"/><path d="m4.5 4.5 15 15"/>',
  redo: '<path d="m15 14.5 4.5-4.5L15 5.5"/><path d="M19.5 10h-10a5 5 0 0 0 0 10H13"/>',
  outline: '<path d="M4.5 6h11"/><path d="M8.5 12h11"/><path d="M8.5 18h7"/><path d="M4.5 9.5V16a2 2 0 0 0 2 2"/><path d="M4.5 12h1.2"/>',
  /* data security: a shield that keeps things safe */
  shield: '<path d="M12 3.7 5.4 6.3v5.2c0 4.1 2.8 7.3 6.6 8.7 3.8-1.4 6.6-4.6 6.6-8.7V6.3Z"/><path d="m9.3 12.1 1.9 1.9 3.6-3.8"/>',
  /* a snapshot: a saved copy, kept behind the current one */
  snapshot: '<path d="M8 4.5h9.5a2 2 0 0 1 2 2V16"/><rect x="4.5" y="7.5" width="12" height="12.5" rx="2"/><path d="m7.9 13.9 2.1 2.1 3.7-3.9"/>',
  import: '<path d="M10 4.5H6.5a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V14"/><path d="M11.5 7v5.5H17"/><path d="m19.5 4.5-8 8"/>',
  changes: '<path d="M13.5 3.5H7.2a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h9.6a2 2 0 0 0 2-2V8.8Z"/><path d="M13.5 3.5v5.3h5.3"/><path d="M12 10.9v4.4"/><path d="M9.8 13.1h4.4"/><path d="M9.8 17.4h4.4"/>',
  /* server mode: the database speaking to the network */
  broadcast: '<circle cx="12" cy="12" r="1.7"/><path d="M8.7 8.7a4.7 4.7 0 0 0 0 6.6"/><path d="M15.3 8.7a4.7 4.7 0 0 1 0 6.6"/><path d="M6.1 6.1a8.4 8.4 0 0 0 0 11.8"/><path d="M17.9 6.1a8.4 8.4 0 0 1 0 11.8"/>',
  wifi: '<path d="M4.6 9.6a10.5 10.5 0 0 1 14.8 0"/><path d="M7.5 12.6a6.4 6.4 0 0 1 9 0"/><path d="M10.3 15.6a2.4 2.4 0 0 1 3.4 0"/><circle cx="12" cy="18.6" r="1" fill="currentColor"/>',
  network: '<rect x="9.2" y="3.8" width="5.6" height="4.6" rx="1.1"/><rect x="3.6" y="15.6" width="5.6" height="4.6" rx="1.1"/><rect x="14.8" y="15.6" width="5.6" height="4.6" rx="1.1"/><path d="M12 8.4V12"/><path d="M6.4 15.6V14a2 2 0 0 1 2-2h7.2a2 2 0 0 1 2 2v1.6"/>',
  phone: '<rect x="7" y="3.5" width="10" height="17" rx="2.3"/><path d="M10.6 17.4h2.8"/>',
  qr: '<rect x="4" y="4" width="6.2" height="6.2" rx="1.2"/><rect x="13.8" y="4" width="6.2" height="6.2" rx="1.2"/><rect x="4" y="13.8" width="6.2" height="6.2" rx="1.2"/><path d="M13.8 13.8h2.4M20 13.8v2.4M13.8 17.2V20h2.4M18.6 18.6H20V20"/>',
  /* platform marks */
  film: '<rect x="3.5" y="5" width="17" height="14" rx="2.2"/><path d="M7.5 5v14M16.5 5v14M3.5 9.7h4M3.5 14.3h4M16.5 9.7h4M16.5 14.3h4"/>',
  gamepad: '<path d="M7.6 8h8.8a4.2 4.2 0 0 1 4.1 3.3l.9 4.4a2.3 2.3 0 0 1-3.9 2l-2.2-2.2H8.7l-2.2 2.2a2.3 2.3 0 0 1-3.9-2l.9-4.4A4.2 4.2 0 0 1 7.6 8Z"/><path d="M8.2 10.6v3M6.7 12.1h3"/><circle cx="15.6" cy="11.2" r=".9" fill="currentColor"/><circle cx="17.3" cy="13" r=".9" fill="currentColor"/>',
  feather: '<path d="M18.8 5.2c-5-1.4-10.6 2.3-11 8.4l-.1 3.6 3.4-.3c6-.6 9.2-6.4 7.7-11.7Z"/><path d="M5 19.5 14.5 10"/>',
  coffee: '<path d="M5 9.5h11v4.8a5.2 5.2 0 0 1-5.2 5.2h-.6A5.2 5.2 0 0 1 5 14.3Z"/><path d="M16 11h1.4a2.4 2.4 0 0 1 0 4.8H16"/><path d="M8.6 3.8c-.8.8-.8 1.7 0 2.5M12.2 3.8c-.8.8-.8 1.7 0 2.5"/>',
  gift: '<rect x="4" y="8.8" width="16" height="4.2" rx="1.2"/><path d="M5.5 13v5.5A1.5 1.5 0 0 0 7 20h10a1.5 1.5 0 0 0 1.5-1.5V13"/><path d="M12 8.8V20"/><path d="M12 8.8C10.6 5 6.9 4.9 6.9 7c0 1.3 2.2 1.8 5.1 1.8s5.1-.5 5.1-1.8c0-2.1-3.7-2-5.1 1.8Z"/>',
  crown: '<path d="M5 17.5 4 8l4.5 3.6L12 5.5l3.5 6.1L20 8l-1 9.5Z"/><path d="M5.5 20.3h13"/>',
  flower: '<path d="M12 12.5c-3 0-5-2.2-5-5.8l2.5 1.6L12 4.8l2.5 3.5L17 6.7c0 3.6-2 5.8-5 5.8Z"/><path d="M12 12.5v7.7"/><path d="M12 17.4c-1.2-1.6-2.8-2.3-4.8-2.2.2 2 1.9 3.3 4.8 3.4"/><path d="M12 17.4c1.2-1.6 2.8-2.3 4.8-2.2-.2 2-1.9 3.3-4.8 3.4"/>',
  chat: '<path d="M6 5h12a2.5 2.5 0 0 1 2.5 2.5v7A2.5 2.5 0 0 1 18 17h-7.5L6 20.4V17a2.5 2.5 0 0 1-2.5-2.5v-7A2.5 2.5 0 0 1 6 5Z"/><path d="M8 10h8M8 13h5"/>',
  bolt: '<path d="M13.4 3.5 5.8 13.3h5.6l-1 7.2 7.8-10.1h-5.8Z"/>',
  gem: '<path d="M7.3 4.5h9.4l3.8 5L12 20 3.5 9.5Z"/><path d="M3.5 9.5h17"/><path d="M9.6 4.5 8.2 9.5 12 20l3.8-10.5-1.4-5"/>',
  paw: '<path d="M8.4 16.8c.8-2.3 2.1-3.4 3.6-3.4s2.8 1.1 3.6 3.4c.7 2-.6 3.4-2.2 3.1-.5-.1-.9-.3-1.4-.3s-.9.2-1.4.3c-1.6.3-2.9-1.1-2.2-3.1Z"/><ellipse cx="6.4" cy="10.6" rx="1.4" ry="1.75"/><ellipse cx="17.6" cy="10.6" rx="1.4" ry="1.75"/><ellipse cx="9.7" cy="6.6" rx="1.4" ry="1.85"/><ellipse cx="14.3" cy="6.6" rx="1.4" ry="1.85"/>',
  mic: '<rect x="9" y="3.5" width="6" height="11" rx="3"/><path d="M6 11.5a6 6 0 0 0 12 0"/><path d="M12 17.5v3"/>',
  pen: '<path d="M12 3.8 17.5 9l-2.4 8.4H8.9L6.5 9Z"/><path d="M12 3.8v7.6"/><circle cx="12" cy="12.6" r="1.3"/><path d="M8.6 20.3h6.8"/>',
  ticket: '<path d="M4 7.5A1.5 1.5 0 0 1 5.5 6h13A1.5 1.5 0 0 1 20 7.5v2.3a2.2 2.2 0 0 0 0 4.4v2.3a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 16.5v-2.3a2.2 2.2 0 0 0 0-4.4Z"/><path d="M14.5 6.5v1.8M14.5 11.1v1.8M14.5 15.7v1.8"/>',
  mail: '<rect x="3.5" y="5.5" width="17" height="13" rx="2"/><path d="m4.6 7.2 7.4 5.8 7.4-5.8"/>',
  /* MCP: one database, several assistants linked to it */
  mcp: '<circle cx="12" cy="12.6" r="2.6"/><circle cx="5.6" cy="6.2" r="1.9"/><circle cx="18.4" cy="6.2" r="1.9"/><circle cx="12" cy="20" r="1.5"/><path d="m7 7.6 3.1 3.1"/><path d="m17 7.6-3.1 3.1"/><path d="M12 15.2v3.3"/>',
  /* indexing: an address book of stars, with its thumb index; what makes the index, and where it runs */
  index: '<rect x="3.8" y="3.8" width="13" height="16.4" rx="2.2"/><path d="M16.8 6.6h2a1.4 1.4 0 0 1 1.4 1.4v1.2a1.4 1.4 0 0 1-1.4 1.4h-2"/><path d="M16.8 13.4h2a1.4 1.4 0 0 1 1.4 1.4V16a1.4 1.4 0 0 1-1.4 1.4h-2"/><path d="M10.3 7.9c.3 2.7 1.4 3.8 4.1 4.1-2.7.3-3.8 1.4-4.1 4.1-.3-2.7-1.4-3.8-4.1-4.1 2.7-.3 3.8-1.4 4.1-4.1Z"/>',
  chip: '<rect x="6.4" y="6.4" width="11.2" height="11.2" rx="2.2"/><path d="M9.6 3.6v2.8M14.4 3.6v2.8M9.6 17.6v2.8M14.4 17.6v2.8M3.6 9.6h2.8M3.6 14.4h2.8M17.6 9.6h2.8M17.6 14.4h2.8"/><circle cx="12" cy="12" r="1.7"/>',
  gpu: '<path d="M3.2 5.4v13.4"/><rect x="5.6" y="6.6" width="15.2" height="9.4" rx="2"/><circle cx="10" cy="11.3" r="2.3"/><circle cx="16.4" cy="11.3" r="2.3"/><path d="M8.6 16v2.6h5.8V16"/>',
  /* statistics: columns, and a star over what they come to; the same as rows */
  stats: '<path d="M4 20.2h16"/><path d="M6.4 20v-5.6"/><path d="M12 20v-8.8"/><path d="M17.6 20v-6.8"/><path d="M17.6 3.8c.3 2.5 1.3 3.5 3.8 3.8-2.5.3-3.5 1.3-3.8 3.8-.3-2.5-1.3-3.5-3.8-3.8 2.5-.3 3.5-1.3 3.8-3.8Z"/>',
  table: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><path d="M3.5 9.5h17"/><path d="M3.5 14.5h17"/><path d="M9.5 9.5v10"/>',
  /* the multimedia page: a picture hung from its nail; how it is looked at, and what is written on it */
  multimedia: '<path d="M12 3.6 6.6 8.4"/><path d="m12 3.6 5.4 4.8"/><rect x="3.8" y="8.4" width="16.4" height="11.8" rx="1.8"/><path d="m6.9 17.2 3.2-3.3a1.2 1.2 0 0 1 1.7 0l1.9 1.9 1.2-1.2a1.2 1.2 0 0 1 1.7 0l1.5 1.5"/><circle cx="15.7" cy="11.7" r=".9" fill="currentColor"/>',
  slides: '<rect x="3.5" y="4.4" width="17" height="12" rx="2"/><path d="M10.5 8.3v4.2a.4.4 0 0 0 .6.3l3.3-2.1a.4.4 0 0 0 0-.6l-3.3-2.1a.4.4 0 0 0-.6.3Z"/><path d="M7.5 20h9"/>',
  /* the files beside the one that is shown: there, or put away */
  strip: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><path d="M9.6 4.5v15"/><path d="M5.9 8.2h1.3M5.9 12h1.3M5.9 15.8h1.3" stroke-width="2"/>',
  'strip-off': '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><path d="M7 4.5v15"/><path d="m12.2 9.2 2.8 2.8-2.8 2.8"/>',
  note: '<path d="M19.5 11V6.5a2 2 0 0 0-2-2h-11a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2H11"/><path d="M8 9h8"/><path d="M8 12.5h4.5"/><path d="m14.2 19.9.7-2.9 4-4a1.5 1.5 0 0 1 2.2 2.2l-4 4Z"/>',
  'text-box': '<rect x="3.8" y="5.2" width="16.4" height="13.6" rx="2"/><path d="M8.6 9.3h6.8"/><path d="M12 9.3v5.6"/>',
  whole: '<rect x="3.5" y="6" width="5" height="12" rx="1.3"/><rect x="10.7" y="6" width="9.8" height="12" rx="1.3"/>',
  crop: '<path d="M7.3 3.5v11.2a2 2 0 0 0 2 2h11.2"/><path d="M3.5 7.3h11.2a2 2 0 0 1 2 2v11.2"/>',
  tiles: '<rect x="4.5" y="4.5" width="6.3" height="6.3" rx="1.4"/><rect x="13.2" y="4.5" width="6.3" height="6.3" rx="1.4"/><rect x="4.5" y="13.2" width="6.3" height="6.3" rx="1.4"/><rect x="13.2" y="13.2" width="6.3" height="6.3" rx="1.4"/>',
  select: '<path d="M4.5 8.2V6.5a2 2 0 0 1 2-2h1.7"/><path d="M15.8 4.5h1.7a2 2 0 0 1 2 2v1.7"/><path d="M19.5 15.8v1.7a2 2 0 0 1-2 2h-1.7"/><path d="M8.2 19.5H6.5a2 2 0 0 1-2-2v-1.7"/><path d="m8.5 12.3 2.5 2.5 4.5-4.8"/>',
  fit: '<path d="M4.5 8.5V6.5a2 2 0 0 1 2-2h2"/><path d="M15.5 4.5h2a2 2 0 0 1 2 2v2"/><path d="M19.5 15.5v2a2 2 0 0 1-2 2h-2"/><path d="M8.5 19.5h-2a2 2 0 0 1-2-2v-2"/><rect x="8.3" y="8.3" width="7.4" height="7.4" rx="1.2"/>',
  shrink: '<path d="M9 4.5V9H4.5"/><path d="M15 4.5V9h4.5"/><path d="M19.5 15H15v4.5"/><path d="M4.5 15H9v4.5"/>',
  repeat: '<path d="m16.8 3.8 2.8 2.8-2.8 2.8"/><path d="M4.5 11.5V9.6a3 3 0 0 1 3-3h12"/><path d="m7.2 20.2-2.8-2.8 2.8-2.8"/><path d="M19.5 12.5v1.9a3 3 0 0 1-3 3h-12"/>',
  bell: '<path d="M6.2 16.6c1.1-1.1 1.5-2.6 1.5-4.9v-.9a4.3 4.3 0 0 1 8.6 0v.9c0 2.3.4 3.8 1.5 4.9Z"/><path d="M12 6.5V4.6"/><path d="M10.2 19.3a2 2 0 0 0 3.6 0"/>',
  'bell-off': '<path d="M8.2 8.8a4.3 4.3 0 0 0-.5 2v.9c0 2.3-.4 3.8-1.5 4.9h10.2"/><path d="M10 7a4.3 4.3 0 0 1 6.3 3.8v.9c0 .9.1 1.6.2 2.3"/><path d="M12 6.5V4.6"/><path d="M10.2 19.3a2 2 0 0 0 3.6 0"/><path d="m4.5 4.5 15 15"/>',
  /* favorites: a star that is given, and the bookmark they are found by, whose own star comes last: that is where the given one lands (features/favorites/toss.js); the first and the last place in a row */
  'star-on': '<path d="M12 4.2 14.3 9l5.2.6-3.9 3.6 1 5.2L12 15.8l-4.6 2.6 1-5.2-3.9-3.6 5.2-.6Z" fill="currentColor"/>',
  'star-post': '<path d="M13.5 3.5H7.2a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h9.6a2 2 0 0 0 2-2V8.8Z"/><path d="M13.5 3.5v5.3h5.3"/><path d="m12 11 .95 1.95 2.15.28-1.58 1.5.4 2.14L12 15.85l-1.92 1.02.4-2.14-1.58-1.5 2.15-.28Z" stroke-width="1.3"/>',
  favorites: '<path d="M5.5 5.3a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2V20a.7.7 0 0 1-1.1.6L12 17.2l-5.4 3.4a.7.7 0 0 1-1.1-.6Z"/><path d="m12 6.1 1.05 2.45 2.66.24-2.01 1.76.59 2.61L12 11.79l-2.29 1.37.59-2.61-2.01-1.76 2.66-.24Z" fill="currentColor" stroke-width=".8"/>',
  'to-front': '<path d="M5 5.5v13"/><path d="M19.5 12H9.2"/><path d="m13.2 8-4 4 4 4"/>',
  'to-end': '<path d="M19 5.5v13"/><path d="M4.5 12h10.3"/><path d="m10.8 8 4 4-4 4"/>',
  'new-tab': '<rect x="3.5" y="4.8" width="17" height="14.4" rx="2.2"/><path d="M3.5 9.2h17"/><path d="M12 11.7v5"/><path d="M9.5 14.2h5"/>',
  /* the list of what somebody has posted, brought here */
  'fetch-list': '<path d="M4.5 6.5h15"/><path d="M4.5 12h7.3"/><path d="M4.5 17.5h5"/><path d="M16.3 10.9v8.2"/><path d="m13 16 3.3 3.3 3.3-3.3"/>',
  /* two ways to search: by what is close, and by a picture */
  fuzzy: '<path d="M4 9.6c2.6-2.7 5.3-2.7 8 0s5.4 2.7 8 0"/><path d="M4 15.4c2.6-2.7 5.3-2.7 8 0s5.4 2.7 8 0"/>',
  'image-search': '<path d="M20.5 10.2V6.7a2.2 2.2 0 0 0-2.2-2.2H5.7a2.2 2.2 0 0 0-2.2 2.2v10.6a2.2 2.2 0 0 0 2.2 2.2h3.8"/><path d="m3.8 16.4 4-4a1.4 1.4 0 0 1 2 0l1.3 1.3"/><circle cx="8.6" cy="8.6" r="1.4"/><circle cx="15.7" cy="15.2" r="3.6"/><path d="m18.4 17.9 2.5 2.5"/>',
};

export const ICON_NAMES = Object.keys(I);

export function Icon({ name, size, stroke = 1.6, className, style, label }) {
  const s = size ?? '1em';
  return (
    <svg
      viewBox="0 0 24 24" width={s} height={s} fill="none" stroke="currentColor" strokeWidth={stroke}
      strokeLinecap="round" strokeLinejoin="round" className={className} style={style}
      role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true}
      dangerouslySetInnerHTML={{ __html: I[name] ?? '' }}
    />
  );
}
