// A ZIP archive without compression (pictures and video are compressed already), for downloads of several files. The Go
// service writes one straight to the browser; here it is put together in memory.

const TABLE = Uint32Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
const crc32 = (bytes) => { let c = 0xffffffff; for (let i = 0; i < bytes.length; i++) c = TABLE[(c ^ bytes[i]) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };

/** Numbers one after the other, each [value, bytes], the lowest byte first. */
function record(fields) {
  const out = new Uint8Array(fields.reduce((sum, [, size]) => sum + size, 0));
  let at = 0;
  for (const [value, size] of fields) for (let i = 0; i < size; i++) out[at++] = (value >>> (8 * i)) & 255;
  return out;
}

/** entries: [{ path, url }] → a Blob. The same address is only read once. */
export async function packZip(entries) {
  const read = new Map(), parts = [], index = [], now = new Date();
  const time = (now.getHours() << 11) | (now.getMinutes() << 5) | (now.getSeconds() >> 1), date = ((now.getFullYear() - 1980) << 9) | ((now.getMonth() + 1) << 5) | now.getDate();
  let offset = 0, indexSize = 0;
  for (const { path, url } of entries) {
    if (!read.has(url)) { const bytes = new Uint8Array(await (await fetch(url)).arrayBuffer()); read.set(url, { blob: new Blob([bytes]), size: bytes.length, crc: crc32(bytes) }); }
    const { blob, size, crc } = read.get(url), name = new TextEncoder().encode(path);
    // names are UTF-8 (bit 11), files are stored as they are
    const common = [[20, 2], [1 << 11, 2], [0, 2], [time, 2], [date, 2], [crc, 4], [size, 4], [size, 4], [name.length, 2], [0, 2]];
    const head = record([[0x04034b50, 4], ...common]), entry = record([[0x02014b50, 4], [20, 2], ...common, [0, 2], [0, 2], [0, 2], [0, 4], [offset, 4]]);
    parts.push(head, name, blob);
    index.push(entry, name);
    offset += head.length + name.length + size;
    indexSize += entry.length + name.length;
  }
  return new Blob([...parts, ...index, record([[0x06054b50, 4], [0, 2], [0, 2], [entries.length, 2], [entries.length, 2], [indexSize, 4], [offset, 4], [0, 2]])], { type: 'application/zip' });
}
