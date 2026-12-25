// Addresses people type or paste: what they point at, and how they are shown.
import { paths } from '../../app/router.jsx';

const POST = new RegExp(`#${paths.post('')}([\\w-]+)`);
const SAFE = /^(https?|mailto):/i;

/**
 * Where an address leads: { postId } for a post of this library, { href } for anywhere else, or null when it is not an
 * address (or one that should not be linked, such as javascript:). "example.com/page" works without its https.
 */
export function linkTarget(input) {
  const raw = String(input ?? '').trim();
  const post = POST.exec(raw);
  if (post) return { postId: post[1] };
  if (!raw || /\s/.test(raw)) return null;
  const href = SAFE.test(raw) ? raw : /^[\w-]+(\.[\w-]+)*\.[a-z]{2,}([/?#:].*)?$/i.test(raw) ? `https://${raw}` : null;
  return href && URL.canParse(href) ? { href } : null;
}

/** The address a link leads to, as text. */
export const addressOf = ({ postId, href }) => (postId ? `#${paths.post(postId)}` : href ?? '');

/** The site part of an address: "example.com". */
export const hostOf = (href) => { try { return new URL(href).host || href; } catch { return href; } };
