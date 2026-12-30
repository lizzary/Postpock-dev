import { useLayoutEffect, useRef, useState } from 'react';
import { density, order } from './studio.js';

/**
 * Has a picture painted, and draws it once it is there. job: see land.worker.js, without S; null while that is not known · rank: how soon it is needed (see order) ·
 * draw(picture, S): put it on the page, S: pixels to a unit → has it been drawn?
 */
export function usePicture(job, rank, draw) {
  const [there, setThere] = useState(false), latest = useRef(draw);
  latest.current = draw;
  const key = job && JSON.stringify(job);
  // a layout effect ends in the moment the canvas is taken away; any other one ends later, and a picture that is finished in between has no canvas
  useLayoutEffect(() => {
    if (!key) return undefined;
    const S = density(), picture = order(`${key}@${S}`, { ...JSON.parse(key), S }, rank);
    let wanted = true;
    picture.ready.then(() => {
      if (!wanted) return;
      latest.current(picture.picture, S);
      setThere(true);
    }, () => { /* its place stays plain */ });
    return () => { wanted = false; picture.release(); };
  }, [key, rank]);
  return there;
}

/**
 * A small picture from the studio. w, h: its size on the page in px · job, rank: see usePicture · children: what holds its place until it is there
 */
export function Painted({ w, h, job, rank = 3, className, style, children }) {
  const canvas = useRef(null);
  const there = usePicture(job, rank, (picture) => {
    Object.assign(canvas.current, { width: picture.width, height: picture.height });
    canvas.current.getContext('2d').drawImage(picture, 0, 0);
  });
  return (
    <span className={className} style={{ display: 'block', position: 'relative', width: w, height: h, ...style }} aria-hidden="true">
      {!there && children}
      <canvas ref={canvas} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', opacity: there ? 1 : 0, transition: 'opacity 420ms var(--ease-out)' }} />
    </span>
  );
}
