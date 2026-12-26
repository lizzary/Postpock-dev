import { useEffect, useRef, useState } from 'react';
import { resolveArt } from '../../art/banners/banners.js';
import s from './Glow.module.css';

/** The light a picture throws on the wall behind it: its colours, spread out until nothing of it can be made out. */
export function Glow({ src }) {
  const [layers, setLayers] = useState([]);                // { key, src }: the last one comes up over the one before
  const seq = useRef(0);
  useEffect(() => { if (src) setLayers((cur) => (cur.at(-1)?.src === src ? cur : [...cur.slice(-1), { key: ++seq.current, src }])); }, [src]);
  return <div className={s.glow} aria-hidden="true">{layers.map((x) => <Light key={x.key} src={x.src} />)}</div>;
}

function Light({ src }) {
  const canvas = useRef(null);
  const [on, setOn] = useState(false);
  useEffect(() => {
    let wanted = true;
    const img = new Image();
    img.onload = () => {
      if (!wanted || !canvas.current) return;
      // made tiny and then drawn larger again: a blur that costs next to nothing
      const small = Object.assign(document.createElement('canvas'), { width: 9, height: 6 }), c = small.getContext('2d'), to = canvas.current.getContext('2d');
      c.imageSmoothingQuality = 'high';
      c.drawImage(img, 0, 0, 9, 6);
      to.imageSmoothingQuality = 'high';
      to.drawImage(small, 0, 0, canvas.current.width, canvas.current.height);
      setOn(true);
    };
    img.src = resolveArt(src);
    return () => { wanted = false; };
  }, [src]);
  return <canvas ref={canvas} width={72} height={48} data-on={on} />;
}
