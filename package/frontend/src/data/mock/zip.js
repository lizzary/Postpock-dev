// A ZIP archive without compression (pictures and video are compressed already), for exports and downloads of several files.
// The Go service writes one straight to the browser; here it is put together in memory.

const TABLE = Uint32Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
const crc32 = (bytes) => { let c = 0xffffffff; for (let i = 0; i < bytes.length; i++) c = TABLE[(c ^ bytes[i]) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };

/** Numbers one after the other, each [value, bytes], the lowest byte first. */
function record(fields) {
  const out = new Uint8Array(fields.reduce((sum, [, size]) => sum + size, 0));
  let at = 0;
  for (const [value, size] of fields) for (let i = 0; i < size; i++) out[at++] = (value >>> (8 * i)) & 255;
  return out;
}

/**
 * entries: [{ path, key, read }] → a Blob. read() gives the content of a file as a Blob; what has the same `key` is only read once.
 * onFile(n): told after every file how many are packed. When it answers false the rest is left, and there is no archive (null).
 */
export async function packZip(entries, onFile = () => true) {
  const known = new Map(), parts = [], index = [], now = new Date();
  const time = (now.getHours() << 11) | (now.getMinutes() << 5) | (now.getSeconds() >> 1), date = ((now.getFullYear() - 1980) << 9) | ((now.getMonth() + 1) << 5) | now.getDate();
  // the time once more, in UTC. Without a field like this the unzip of Linux and macOS reads names as if they were not UTF-8
  const extra = record([[0x5455, 2], [5, 2], [1, 1], [Math.floor(now / 1000), 4]]);
  let offset = 0, indexSize = 0, n = 0;
  for (const { path, key, read } of entries) {
    if (!known.has(key)) { const blob = await read(); known.set(key, { blob, size: blob.size, crc: crc32(new Uint8Array(await blob.arrayBuffer())) }); }
    const { blob, size, crc } = known.get(key), name = new TextEncoder().encode(path);
    // names are UTF-8 (bit 11), files are stored as they are
    const common = [[20, 2], [1 << 11, 2], [0, 2], [time, 2], [date, 2], [crc, 4], [size, 4], [size, 4], [name.length, 2], [extra.length, 2]];
    const head = record([[0x04034b50, 4], ...common]), entry = record([[0x02014b50, 4], [20, 2], ...common, [0, 2], [0, 2], [0, 2], [0, 4], [offset, 4]]);
    parts.push(head, name, extra, blob);
    index.push(entry, name, extra);
    offset += head.length + name.length + extra.length + size;
    indexSize += entry.length + name.length + extra.length;
    if (!onFile(++n)) return null;
  }
  return new Blob([...parts, ...index, record([[0x06054b50, 4], [0, 2], [0, 2], [entries.length, 2], [entries.length, 2], [indexSize, 4], [offset, 4], [0, 2]])], { type: 'application/zip' });
}
