// The body of a post: a list of blocks in reading order.
//
//   text    paragraph { children } · heading { level: 1–3, children } · quote { blocks }
//           list { ordered, start, items: [blocks, …] } · code { language, text } · divider
//   files   image { fileId, caption } · video { fileId } · audio { fileId, title } · file { fileId }
//   cards   linkCard { postId } for a post of this library · linkCard { href, title, description, image }
//
// children is inline text: [{ text, bold, italic, underline, strike, code, size, href | postId }]. A "\n" in it is a
// line break, size is in px, and what does not apply is left out. Quotes and list items hold text blocks only.

/** Readable text for the article summary when the subtitle is blank. */
export function plainText(blocks) {
  return blocks.map((b) => {
    switch (b.type) {
      case 'paragraph': case 'heading': return b.children.map((c) => c.text).join('');
      case 'quote': return plainText(b.blocks);
      case 'list': return b.items.map(plainText).join('\n');
      case 'code': return b.text;
      case 'image': return b.caption ?? '';
      case 'linkCard': return [b.title, b.description].filter(Boolean).join('\n');
      default: return '';
    }
  }).filter(Boolean).join('\n');
}
