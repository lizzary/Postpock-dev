// How long PostPock is in use, for the statistics.
import { useEffect } from 'react';
import { events, stats } from '../data/api/index.js';

const LOOK = 5_000, REPORT = 60_000, IDLE_AFTER = 5 * 60_000;
/** Signs that somebody is there. A video or a piece of music that is playing counts as well (timeupdate). */
const SIGNS = ['pointermove', 'pointerdown', 'keydown', 'wheel', 'scroll', 'timeupdate'];

/** Counts the time while the window is in front and not left alone. Reported soon after the start, then once a minute, and when it is left. */
export function useUseClock() {
  useEffect(() => {
    let looked = Date.now(), sign = looked, front = !document.hidden, counted = 0, enough = LOOK;
    const look = () => {
      const now = Date.now(), passed = now - looked;
      // much more time than there should be: the computer was asleep
      if (front && passed > 0 && passed < 3 * LOOK) counted += Math.max(0, Math.min(now, sign + IDLE_AFTER) - looked);
      looked = now;
    };
    const report = () => {
      const seconds = Math.floor(counted / 1000);
      counted %= 1000;
      enough = REPORT;
      if (seconds) stats.addUse(seconds);
    };
    const onSign = () => {
      const now = Date.now();
      if (now - sign >= IDLE_AFTER) look();
      sign = now;
    };
    const leave = () => { look(); front = false; report(); };
    const onTurn = () => {
      if (document.hidden) leave();
      else { look(); front = true; onSign(); }
    };
    // A reset unmounts the library. Never send its remainder to a new database.
    const unsubscribe = events.subscribe((topic) => {
      if (topic === 'reset') { counted = 0; front = false; }
    });
    const timer = setInterval(() => { look(); if (counted >= enough) report(); }, LOOK);
    for (const type of SIGNS) window.addEventListener(type, onSign, { capture: true, passive: true });
    document.addEventListener('visibilitychange', onTurn);
    window.addEventListener('pagehide', leave);
    window.addEventListener('pageshow', onTurn);
    return () => {
      clearInterval(timer);
      unsubscribe();
      for (const type of SIGNS) window.removeEventListener(type, onSign, { capture: true });
      document.removeEventListener('visibilitychange', onTurn);
      window.removeEventListener('pagehide', leave);
      window.removeEventListener('pageshow', onTurn);
    };
  }, []);
}
