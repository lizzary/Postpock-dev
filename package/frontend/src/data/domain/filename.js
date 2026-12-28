// Immediate feedback while editing. The service validates the actual template
// and is solely responsible for expanding keys, resolving collisions and naming.
const illegal = /[<>:"|?*\p{Cc}]/gu;
const reserved = /^(con|prn|aux|nul|conin\$|conout\$|com[1-9¹²³]|lpt[1-9¹²³]) *(\.|$)/i;

export function stripIllegal(text) {
  const clean = text.replace(illegal, '');
  return { text: clean, removed: text.length - clean.length };
}

export function validateTemplate(tokens) {
  const shape = tokens.map((part) => part.type === 'key' ? '#' : part.text).join('');
  if (!shape.trim()) return ['empty'];
  const errors = new Set();
  if (/^([\\/]|[A-Za-z]:)/.test(shape)) errors.add('absolute');
  const segments = shape.split(/[\\/]/);
  segments.forEach((segment, i) => {
    const last = i === segments.length - 1;
    if (!segment.trim()) errors.add(last ? 'missingFilename' : 'emptyDirectory');
    else if (segment === '.' || segment === '..') errors.add('dotSegment');
    else {
      if (reserved.test(segment)) errors.add('reserved');
      if (!last && /[. ]$/.test(segment)) errors.add('trailingDotOrSpace');
    }
  });
  return [...errors];
}
