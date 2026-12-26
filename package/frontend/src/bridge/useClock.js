// How long PostPock is in use, for the statistics.
import { useEffect } from 'react';
import { IDLE_AFTER, stats } from '../data/api/index.js';

const LOOK = 5_000, REPORT = 60_000;
/** Signs that somebody is there. A video or a piece of music that is playing counts as well (timeupdate). */
const SIGNS = ['pointermove', 'pointerdown', 'keydown', 'wheel', 'scroll', 'timeupdate'];

/** Counts the time while the window is in front and not left alone. Reported soon after the start, then once a minute, and when it is left. */
export function useUseClock() {
  useEffect(() => {
    let looked = Date.now(), sign = looked, front = !document.hidden, counted = 0, enough = LOOK;
    const look = () => {
      const now = Date.now(), passed = now - looked;
      looked = now;
      // much more time than there should be: the computer was asleep
      if (front && now - sign < IDLE_AFTER && passed < 3 * LOOK) counted += passed;
    };
    const report = () => { const seconds = Math.round(counted / 1000); counted = 0; enough = REPORT; if (seconds) stats.addUse(seconds); };
    const onSign = () => { sign = Date.now(); };
    const onTurn = () => { look(); front = !document.hidden; if (front) onSign(); else report(); };
    const timer = setInterval(() => { look(); if (counted >= enough) report(); }, LOOK);
    for (const type of SIGNS) window.addEventListener(type, onSign, { capture: true, passive: true });
    document.addEventListener('visibilitychange', onTurn);
    return () => {
      clearInterval(timer);
      for (const type of SIGNS) window.removeEventListener(type, onSign, { capture: true });
      document.removeEventListener('visibilitychange', onTurn);
    };
  }, []);
}
