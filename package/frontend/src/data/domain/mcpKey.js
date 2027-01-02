// What an MCP key may do, and what it reaches. Both have to agree: the permissions say which tools an assistant has, the
// scope says which platforms and authors they work on. The scope gets narrower from level to level. Nothing on a platform
// that is not chosen can be reached, and neither can the posts of an author who is not.

// ------------------------------------------------------------------ permissions
/** The permissions of each level, as the page names them. Exporting stands apart from the levels. */
export const PERMISSIONS = {
  platform: ['query', 'create', 'edit', 'delete'],
  author: ['query', 'create', 'edit', 'delete'],
  post: ['view', 'create', 'editMeta', 'editContent', 'delete'],
};
export const LEVELS = Object.keys(PERMISSIONS);
/** The one of each level that only looks. */
export const LOOK = { platform: 'query', author: 'query', post: 'view' };
/** What is done to something that is there already, and that therefore has to be found first. */
const CHANGES = ['edit', 'editMeta', 'editContent', 'delete'];

const build = (has, exports) => ({
  ...Object.fromEntries(LEVELS.map((level) => [level, Object.fromEntries(PERMISSIONS[level].map((p) => [p, has(level, p)]))])),
  export: exports,
});
export const PRESETS = {
  /** look, nothing else */
  read: () => build((level, p) => p === LOOK[level], false),
  /** look, and tidy up details (names, covers, dates) */
  organize: () => build((level, p) => p === LOOK[level] || p === 'edit' || p === 'editMeta', false),
  full: () => build(() => true, true),
};
export const samePermissions = (a, b) => !!a.export === !!b.export && LEVELS.every((level) => PERMISSIONS[level].every((p) => !!a[level]?.[p] === !!b[level]?.[p]));
/** The name of the preset that a set of permissions is, or 'custom'. */
export const presetOf = (permissions) => Object.keys(PRESETS).find((name) => samePermissions(permissions, PRESETS[name]())) ?? 'custom';
export const anyOf = (permissions, level) => PERMISSIONS[level].some((p) => permissions[level]?.[p]);
export const allowsAnything = (permissions) => !!permissions.export || LEVELS.some((level) => anyOf(permissions, level));

/**
 * Give or take away one permission, level: null for exporting. What is changed or deleted has to be found first, and posts are
 * only exported by who may read them, so looking comes along. It can still be taken away afterwards: the service allows that.
 */
export function grant(permissions, level, action, on) {
  const next = { ...permissions, ...(level ? { [level]: { ...permissions[level], [action]: on } } : { export: on }) };
  if (on && level && CHANGES.includes(action)) next[level][LOOK[level]] = true;
  if (on && !level) next.post = { ...next.post, view: true };
  return next;
}
/** Is something allowed on a level that an assistant will hardly find, because it may not look? */
export const isBlind = (permissions, level) => !permissions[level]?.[LOOK[level]] && CHANGES.some((p) => permissions[level]?.[p]);

// ------------------------------------------------------------------ scope
// A scope is { platforms: Set of places, authors: Set of IDs, along: Set of places }. While somebody chooses, `authors` also
// keeps those of platforms that were taken out again: they are out of reach, and back when their platform is. `along` has
// the platforms that nobody chose, but that came with one of their authors.

/** Where a platform is: a place for each open database that has it, since it can have another ID there. With one database that is its ID. */
export const placesOf = (platform) => platform.sources?.map((s) => `${s.databaseId}/${s.id}`) ?? [platform.id];
/** The place of an author. */
export const placeOf = (author) => (author.databaseId ? author.databaseId + '/' : '') + (author.localPlatformId ?? author.platformId);
/** The ID of the platform at a place. */
export const idAt = (place) => place.slice(place.indexOf('/') + 1);

export const noScope = () => ({ platforms: new Set(), authors: new Set(), along: new Set() });
const copy = ({ platforms, authors, along }) => ({ platforms: new Set(platforms), authors: new Set(authors), along: new Set(along) });

/** Is a platform in a scope: 'on', 'off', or 'mixed' when it is so in some of the databases only. */
export function holds(scope, platform) {
  const places = placesOf(platform), n = places.filter((p) => scope.platforms.has(p)).length;
  return n === places.length ? 'on' : n ? 'mixed' : 'off';
}
/** The authors a scope reaches, out of `authors`. */
export const reached = (scope, authors) => authors.filter((a) => scope.authors.has(a.id) && scope.platforms.has(placeOf(a)));

/**
 * Take platforms in or out. What comes in does so with the authors it had before it was taken out, and with all of them if there
 * were none: then they can be narrowed down. What goes takes its authors with it.
 */
export function choosePlatforms(scope, platforms, on, { authors }) {
  const next = copy(scope);
  for (const place of platforms.flatMap(placesOf)) {
    next.along.delete(place);
    if (!on) next.platforms.delete(place);
    else if (!next.platforms.has(place)) {
      next.platforms.add(place);
      const own = authors.filter((a) => placeOf(a) === place);
      if (!own.some((a) => next.authors.has(a.id))) for (const a of own) next.authors.add(a.id);
    }
  }
  return next;
}

/**
 * Take authors in or out. The platform of somebody who comes in comes along, with nobody else. It goes again when the last of
 * its authors does, unless it was chosen itself.
 */
export function chooseAuthors(scope, chosen, on, { authors, platforms }) {
  const next = copy(scope);
  if (!on) {
    for (const a of chosen) next.authors.delete(a.id);
    const left = new Set(reached(next, authors).map(placeOf));
    for (const places of platforms.map(placesOf)) {
      if (places.some((p) => next.along.has(p)) && !places.some((p) => left.has(p))) for (const p of places) if (next.along.delete(p)) next.platforms.delete(p);
    }
    return next;
  }
  const missing = new Set(chosen.map(placeOf).filter((place) => !next.platforms.has(place)));
  for (const places of platforms.map(placesOf)) {
    if (!places.some((p) => missing.has(p))) continue;
    for (const p of places) if (!next.platforms.has(p)) { missing.add(p); next.platforms.add(p); next.along.add(p); }
  }
  for (const a of authors) if (missing.has(placeOf(a))) next.authors.delete(a.id);
  for (const a of chosen) next.authors.add(a.id);
  return next;
}

/** A scope without what it does not reach, or what is not there any more. This is what is saved. */
export function settled(scope, { authors, platforms }) {
  const there = new Set(platforms.flatMap(placesOf));
  return { platforms: new Set([...scope.platforms].filter((p) => there.has(p))), authors: new Set(reached(scope, authors).map((a) => a.id)), along: new Set() };
}
const same = (a, b) => a.size === b.size && [...a].every((x) => b.has(x));
export function sameScope(a, b, directory) {
  const [x, y] = [settled(a, directory), settled(b, directory)];
  return same(x.platforms, y.platforms) && same(x.authors, y.authors);
}

// Somebody can take their time, while an assistant creates authors and another page changes the same key. So only the
// difference is remembered, and put on top of whatever the key reaches by then.
const difference = (before, after) => new Map([...[...after].filter((x) => !before.has(x)).map((x) => [x, true]), ...[...before].filter((x) => !after.has(x)).map((x) => [x, false])]);
const put = (base, changes) => { const next = new Set(base); for (const [x, on] of changes) if (on) next.add(x); else next.delete(x); return next; };
export const scopeEdit = (before, after) => ({ platforms: difference(before.platforms, after.platforms), authors: difference(before.authors, after.authors), along: after.along });
export const applyEdit = (scope, edit) => (edit ? { platforms: put(scope.platforms, edit.platforms), authors: put(scope.authors, edit.authors), along: edit.along } : scope);
