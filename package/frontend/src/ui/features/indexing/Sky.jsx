import { useEffect, useRef } from 'react';
import s from './Sky.module.css';

const MOST = 1200;             // stars; a larger library is drawn to scale
const SIZE = 460, R = SIZE / 2;
const CREAM = [246, 240, 222], GOLD = [241, 205, 112], DARK = [138, 168, 214];

/** The same number every time for the same star. */
const chance = (i, salt) => { const x = Math.sin(i * 127.1 + salt * 311.7) * 43758.5453; return x - Math.floor(x); };

/** Two arms winding out from the middle: the oldest posts at the heart, the newest at the rim. */
function starsFor(n) {
  return Array.from({ length: n }, (_, i) => {
    const out = ((i + 0.5) / n) ** 0.72, loose = (chance(i, 1) + chance(i, 2) + chance(i, 3)) / 1.5 - 1;
    // most keep to an arm, more loosely the nearer the middle; a third are strewn between them
    const stray = chance(i, 9) < 0.34 ? (chance(i, 10) - 0.5) * Math.PI : 0;
    const angle = (i % 2) * Math.PI + out * 5.6 + loose * (1.5 - out * 0.85) + stray, r = R * (0.02 + out * 0.93) * (1 + (chance(i, 4) - 0.5) * 0.24);
    const big = chance(i, 5) ** 7;
    return { x: R + Math.cos(angle) * r, y: R + Math.sin(angle) * r, size: 0.65 + chance(i, 6) * 0.5 + big * 1.5, gold: chance(i, 7) < 0.3, glow: 0.5 + chance(i, 8) * 0.45, light: null };
  });
}

/**
 * The library as a small galaxy, one star for each post. Those that are indexed shine; while others are being indexed
 * they flicker, and light up as they are done. Only a picture: what it shows is said in words beside it.
 */
export function Sky({ total, indexed, queued }) {
  const canvas = useRef(null);
  const stars = useRef([]);
  const n = Math.min(MOST, total);
  useEffect(() => { stars.current = starsFor(n); }, [n]);
  useEffect(() => {
    const el = canvas.current, ctx = el.getContext('2d'), scale = Math.min(2, window.devicePixelRatio || 1);
    el.width = el.height = SIZE * scale;
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
    const lit = total ? Math.floor((indexed / total) * n) : 0, busy = total ? Math.ceil((queued / total) * n) : 0;
    let frame = 0, last = 0;
    const draw = (now) => {
      if (now - last < 40) { frame = requestAnimationFrame(draw); return; }        // 25 pictures a second are plenty
      last = now;
      let moving = false;
      ctx.setTransform(scale, 0, 0, scale, 0, 0);
      ctx.clearRect(0, 0, SIZE, SIZE);
      stars.current.forEach((star, i) => {
        const goal = i < lit ? 1 : i < lit + busy && !still ? 0.35 + 0.35 * Math.sin(now / 260 + i * 1.7) : 0;
        star.light = star.light == null || still ? goal : star.light + (goal - star.light) * 0.14;
        if (Math.abs(goal - star.light) > 0.01) moving = true; else star.light = goal;
        const to = star.gold ? GOLD : CREAM, l = star.light, c = DARK.map((v, k) => Math.round(v + (to[k] - v) * l));
        ctx.fillStyle = `rgba(${c}, ${0.26 + (star.glow - 0.26) * l})`;
        ctx.beginPath();
        ctx.arc(star.x, star.y, star.size * (0.8 + 0.2 * l), 0, 7);
        ctx.fill();
      });
      if (moving || (busy && !still)) frame = requestAnimationFrame(draw);
    };
    frame = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(frame);
  }, [n, total, indexed, queued]);
  return <div className={s.sky} aria-hidden="true"><div className={s.tilt}><span className={s.heart} /><canvas ref={canvas} className={s.stars} /></div></div>;
}
