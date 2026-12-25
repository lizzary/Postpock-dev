// Markdown on the clipboard: pasted text that is written in it arrives formatted, and copied blocks leave as Markdown
// for places that only take plain text.
import MarkdownIt from 'markdown-it';
import cjkFriendly from 'markdown-it-cjk-friendly';
import { MarkdownParser, MarkdownSerializer } from 'prosemirror-markdown';
import { Slice } from 'prosemirror-model';
import { addressOf, linkTarget } from '../../../lib/address.js';
import { schema } from './schema.js';

// ------------------------------------------------------------------ in
// Line breaks count (posts are not wrapped at 80 columns); indented code is off, or indented prose would turn into it.
const reader = new MarkdownIt({ html: false, linkify: true, breaks: true }).use(cjkFriendly).disable(['code', 'table']);
reader.linkify.set({ fuzzyLink: false, fuzzyEmail: false });
reader.validateLink = (href) => !!linkTarget(href);
// A picture in Markdown is only an address somewhere else, and the library keeps files: it becomes a link.
reader.core.ruler.push('images_as_links', ({ tokens, Token }) => {
  for (const block of tokens) {
    block.children = block.children?.flatMap((tk) => {
      if (tk.type !== 'image') return [tk];
      const open = new Token('link_open', 'a', 1), text = new Token('text', '', 0);
      open.attrs = [['href', tk.attrGet('src')]];
      text.content = tk.content || tk.attrGet('src');
      return [open, text, new Token('link_close', 'a', -1)];
    }) ?? null;
  }
});
const parser = new MarkdownParser(schema, reader, {
  paragraph: { block: 'paragraph' },
  heading: { block: 'heading', getAttrs: (tk) => ({ level: Math.min(3, Number(tk.tag[1])) }) },
  blockquote: { block: 'quote' },
  bullet_list: { block: 'bullet_list' },
  ordered_list: { block: 'ordered_list', getAttrs: (tk) => ({ start: Number(tk.attrGet('start')) || 1 }) },
  list_item: { block: 'list_item' },
  fence: { block: 'code_block', getAttrs: (tk) => ({ language: tk.info.trim().split(/\s/)[0] || null }), noCloseToken: true },
  hr: { node: 'divider' },
  hardbreak: { node: 'hard_break' },
  softbreak: { node: 'hard_break' },
  strong: { mark: 'bold' },
  em: { mark: 'italic' },
  s: { mark: 'strike' },
  code_inline: { mark: 'code', noCloseToken: true },
  link: { mark: 'link', getAttrs: (tk) => linkTarget(tk.attrGet('href')) },
});

const BLOCK_SIGN = /^ {0,3}(#{1,6} |[-*+] |\d{1,3}[.)] |> ?|```|~~~|(-{3,}|\*{3,}|_{3,})\s*$)/m;
const INLINE_SIGN = /\*\*[^*\n]+\*\*|__[^_\n]+__|~~[^~\n]+~~|`[^`\n]+`|\[[^\]\n]+\]\([^)\s]+\)/;
/** Formatted text from a page; the likes of a code editor only wrap plain lines in <div> and <span>. */
const FORMATTED = /<(p|h[1-6]|ul|ol|li|a|b|strong|em|i|blockquote|table|img)[\s>]/i;

/** What pasted text says in Markdown, or null when it should be pasted as it is. */
export function markdownSlice(text, html) {
  if (FORMATTED.test(html) || !(BLOCK_SIGN.test(text) || INLINE_SIGN.test(text))) return null;
  const doc = parser.parse(text);
  // a single paragraph goes into the line it is pasted on
  const inline = doc.childCount === 1 && doc.firstChild.type === schema.nodes.paragraph;
  return new Slice(doc.content, inline ? 1 : 0, inline ? 1 : 0);
}

// ------------------------------------------------------------------ out
const wrapped = (marker) => ({ open: marker, close: marker, mixable: true, expelEnclosingWhitespace: true });
const nameOf = ({ attrs: { file } }) => `[${file.name}${file.ext ? `.${file.ext}` : ''}]`;
const unitName = (state, node) => { state.write(nameOf(node)); state.closeBlock(node); };
const writer = new MarkdownSerializer({
  paragraph: (state, node) => { state.renderInline(node); state.closeBlock(node); },
  heading: (state, node) => { state.write(`${'#'.repeat(node.attrs.level)} `); state.renderInline(node, false); state.closeBlock(node); },
  quote: (state, node) => state.wrapBlock('> ', null, node, () => state.renderContent(node)),
  bullet_list: (state, node) => state.renderList(node, '  ', () => '- '),
  ordered_list: (state, node) => state.renderList(node, '   ', (i) => `${node.attrs.start + i}. `),
  list_item: (state, node) => state.renderContent(node),
  code_block: (state, node) => { state.write(`\`\`\`${node.attrs.language ?? ''}\n`); state.text(node.textContent, false); state.write('\n```'); state.closeBlock(node); },
  divider: (state, node) => { state.write('---'); state.closeBlock(node); },
  image: unitName, video: unitName, audio: unitName, file: unitName,
  link_card: (state, node) => { state.write(`[${node.attrs.title || addressOf(node.attrs)}](${addressOf(node.attrs)})`); state.closeBlock(node); },
  text: (state, node) => state.text(node.text),
  hard_break: (state) => state.write('\n'),
}, {
  link: { open: '[', close: (_state, { attrs }) => `](${addressOf(attrs)})` },
  size: { open: '', close: '' },
  bold: wrapped('**'), italic: wrapped('*'), underline: { open: '', close: '' }, strike: wrapped('~~'),
  code: { open: '`', close: '`', escape: false },
});

/** The plain-text form of copied content: a stretch of one line as it reads, anything larger as Markdown. */
export function markdownText(slice) {
  let line = slice.content;
  for (let depth = 1; depth < slice.openStart && line.childCount === 1; depth++) line = line.firstChild.content;
  if (slice.openStart && line.childCount === 1 && line.firstChild.isTextblock) return line.firstChild.textBetween(0, line.firstChild.content.size, null, '\n');
  return writer.serialize(schema.topNodeType.create(null, slice.content), { tightLists: true });
}
