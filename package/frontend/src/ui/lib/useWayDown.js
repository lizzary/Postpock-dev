import { useEffect } from 'react';

const DOWN = 28, UP = 12;        // px to go in one direction before it counts

/**
 * Says on the root (data-down) while somebody is on the way down a page: then what lies over its lower edge steps aside. It
 * is back as soon as they turn round, and at both ends of the page. again: says something else on another page
 */
export function useWayDown(again) {
  useEffect(() => {
    const root = document.documentElement;
    let turned = window.scrollY, last = turned, way = 0;
    const put = (down) => root.toggleAttribute('data-down', down);
    const on = () => {
      const y = window.scrollY, next = Math.sign(y - last) || way;
      if (next !== way) { way = next; turned = last; }
      last = y;
      if (y < 60 || y > root.scrollHeight - innerHeight - 40) put(false);
      else if (Math.abs(y - turned) > (way > 0 ? DOWN : UP)) put(way > 0);
    };
    put(false);
    window.addEventListener('scroll', on, { passive: true });
    return () => { window.removeEventListener('scroll', on); put(false); };
  }, [again]);
}
