// Between the blocks of a post body (data/domain/content.js) and the editor's document.
import { hostOf } from '../../../lib/address.js';
import { schema } from './schema.js';

const PLAIN_MARKS = ['bold', 'italic', 'underline', 'strike', 'code'];

// ------------------------------------------------------------------ blocks → document
function inlineNodes(children) {
  return children.flatMap((run) => {
    const marks = PLAIN_MARKS.filter((name) => run[name]).map((name) => schema.mark(name));
    if (run.size) marks.push(schema.mark('size', { px: run.size }));
    if (run.href || run.postId) marks.push(schema.mark('link', { href: run.href, postId: run.postId }));
    return run.text.split('\n').flatMap((line, i) => [
      ...(i ? [schema.node('hard_break', null, null, marks)] : []),
      ...(line ? [schema.text(line, marks)] : []),
    ]);
  });
}

function nodeOf({ type, ...b }) {
  switch (type) {
    case 'paragraph': return schema.node('paragraph', null, inlineNodes(b.children));
    case 'heading': return schema.node('heading', { level: b.level }, inlineNodes(b.children));
    case 'quote': return schema.node('quote', null, b.blocks.map(nodeOf));
    case 'list': return schema.node(b.ordered ? 'ordered_list' : 'bullet_list', b.ordered ? { start: b.start } : null, b.items.map((item) => schema.node('list_item', null, item.map(nodeOf))));
    case 'code': return schema.node('code_block', { language: b.language }, b.text ? schema.text(b.text) : null);
    case 'divider': return schema.node('divider');
    case 'linkCard': return schema.node('link_card', b);
    default: return b.file ? schema.node(type, { file: b.file, caption: b.caption ?? '', title: b.title ?? '' }) : null;
  }
}

/** The document of a body. It always ends in a paragraph, so there is somewhere to go on writing. */
export function toDoc(blocks) {
  const nodes = blocks.map(nodeOf).filter(Boolean);
  if (nodes.at(-1)?.type !== schema.nodes.paragraph) nodes.push(schema.node('paragraph'));
  return schema.node('doc', null, nodes);
}

// ------------------------------------------------------------------ document → blocks
function runsOf(node) {
  const runs = [];
  let format = null;
  node.forEach((child) => {
    const text = child.isText ? child.text : '\n';
    if (format && child.marks.length === format.length && child.marks.every((m, i) => m.eq(format[i]))) { runs.at(-1).text += text; return; }
    format = child.marks;
    const run = { text };
    for (const { type, attrs } of child.marks) {
      if (type.name === 'link') Object.assign(run, attrs.postId ? { postId: attrs.postId } : { href: attrs.href });
      else if (type.name === 'size') run.size = attrs.px;
      else run[type.name] = true;
    }
    runs.push(run);
  });
  return runs;
}

function blockOf(node) {
  const { type: { name }, attrs } = node;
  switch (name) {
    case 'paragraph': return { type: 'paragraph', children: runsOf(node) };
    case 'heading': return { type: 'heading', level: attrs.level, children: runsOf(node) };
    case 'quote': return { type: 'quote', blocks: node.children.map(blockOf) };
    case 'bullet_list': return { type: 'list', ordered: false, items: node.children.map((item) => item.children.map(blockOf)) };
    case 'ordered_list': return { type: 'list', ordered: true, start: attrs.start, items: node.children.map((item) => item.children.map(blockOf)) };
    case 'code_block': return { type: 'code', language: attrs.language, text: node.textContent };
    case 'divider': return { type: 'divider' };
    case 'link_card':
      if (attrs.postId) return { type: 'linkCard', postId: attrs.postId };
      return attrs.href ? { type: 'linkCard', href: attrs.href, title: attrs.title.trim() || hostOf(attrs.href), description: attrs.description.trim(), image: attrs.image } : null;
    default: {
      const block = { type: name, ...(attrs.file.id ? { fileId: attrs.file.id } : { upload: attrs.file }) };
      if (name === 'image') block.caption = attrs.caption.trim() || null;
      if (name === 'audio') block.title = attrs.title.trim();
      return block;
    }
  }
}

/** The body a document makes: cards that lead nowhere yet and the empty lines at its end are left out. */
export function toBlocks(doc) {
  const blocks = doc.children.map(blockOf).filter(Boolean);
  while (blocks.at(-1)?.type === 'paragraph' && !blocks.at(-1).children.length) blocks.pop();
  return blocks;
}
