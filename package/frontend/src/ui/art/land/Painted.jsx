import { useLayoutEffect, useRef, useState } from 'react';
import { density, order } from './studio.js';

/**
 * A small picture from the studio. w, h: its size on the page in px · job: see land.worker.js, without S · children:
 * what holds its place until it is there · rank: how soon it is needed (see order)
 */
export function Painted({ w, h, job, rank = 3, className, style, children }) {
  const canvas = useRef(null);
  const [there, setThere] = useState(false);
  const key = JSON.stringify(job);
  // a layout effect ends in the moment the canvas is taken away; any other one ends later, and a picture that is finished in between has no canvas
  useLayoutEffect(() => {
    const S = density(), picture = order(`${key}@${S}`, { ...JSON.parse(key), S }, rank);
    let wanted = true;
    picture.ready.then(() => {
      if (!wanted) return;
      Object.assign(canvas.current, { width: picture.picture.width, height: picture.picture.height });
      canvas.current.getContext('2d').drawImage(picture.picture, 0, 0);
      setThere(true);
    }, () => { /* its place stays plain */ });
    return () => { wanted = false; picture.release(); };
  }, [key, rank]);
  return (
    <span className={className} style={{ display: 'block', position: 'relative', width: w, height: h, ...style }} aria-hidden="true">
      {!there && children}
      <canvas ref={canvas} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', opacity: there ? 1 : 0, transition: 'opacity 420ms var(--ease-out)' }} />
    </span>
  );
}
