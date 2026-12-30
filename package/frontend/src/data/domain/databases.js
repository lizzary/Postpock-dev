const partsOf = (path) => path.split(/[\\/]+/).filter(Boolean);

/**
 * What databases are called: the folder they are in, with as many of the folders above it as it takes to tell them apart.
 * `data`, as PostPock names the folder of its own accord, says nothing by itself, and neither does a number.
 */
export function databaseNames(paths) {
  const all = paths.map(partsOf), tail = (parts, n) => parts.slice(-n).join('\\');
  return all.map((own, i) => {
    let n = /^(data|\d+)$/i.test(own.at(-1)) ? 2 : 1;
    const taken = () => all.some((other, j) => j !== i && tail(other, n).toLowerCase() === tail(own, n).toLowerCase());
    while (n < own.length && taken()) n++;
    return tail(own, n);
  });
}

/** The drives some folders are on, each once: ['C', 'E'] */
export const drivesOf = (paths) => [...new Set(paths.map((path) => /^([a-z]):/i.exec(path)?.[1].toUpperCase()).filter(Boolean))].sort();

export const DATABASE_SLOTS = 8;
/**
 * A number from 0 to 7 for each database, to know it again by (see --database-0 …). It comes from the ID, so that a database
 * keeps it when others come and go, or when another one becomes the primary one. → Map(id → number)
 */
export function databaseSlots(ids) {
  const slots = new Map(), taken = new Set();
  for (const id of [...ids].sort()) {
    let slot = 0;
    for (const c of id) slot = (slot * 31 + c.charCodeAt(0)) >>> 0;
    slot %= DATABASE_SLOTS;
    while (taken.has(slot) && taken.size < DATABASE_SLOTS) slot = (slot + 1) % DATABASE_SLOTS;
    taken.add(slot);
    slots.set(id, slot);
  }
  return slots;
}
