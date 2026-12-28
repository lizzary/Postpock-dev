// The document the editor works on. Its text blocks and marks are the ones of a post body (see data/domain/content.js);
// pictures, players, files and link cards are units: they stand between the text blocks, and React draws them (units.jsx).
import { Schema } from 'prosemirror-model';
import { headingTag } from '../../../components/content.jsx';
import { addressOf, linkTarget } from '../../../lib/address.js';
import s from '../../../components/content.module.css';

/** A unit travels through the clipboard as its attributes; addresses that come back in are checked like any other. */
const unit = (name, attrs) => ({
  group: 'unit', atom: true, draggable: true,
  attrs: Object.fromEntries(Object.entries(attrs).map(([k, value]) => [k, { default: value }])),
  toDOM: (node) => ['div', { 'data-unit': name, 'data-attrs': JSON.stringify(node.attrs) }],
  parseDOM: [{
    tag: `div[data-unit="${name}"]`,
    getAttrs: (dom) => {
      try {
        const given = JSON.parse(dom.dataset.attrs);
        if (name === 'link_card') return { ...given, href: linkTarget(given.href)?.href ?? null };
        return given.file?.url !== undefined && given;
      } catch { return false; }
    },
  }],
});

const mark = (tag, parse = [], spec = {}) => ({ parseDOM: [{ tag }, ...parse], toDOM: () => [tag, 0], ...spec });

export const schema = new Schema({
  nodes: {
    doc: { content: '(block | unit)+' },
    paragraph: { group: 'block', content: 'inline*', parseDOM: [{ tag: 'p' }], toDOM: () => ['p', 0] },
    heading: {
      group: 'block', content: 'inline*', defining: true, attrs: { level: { default: 1 } },
      parseDOM: [1, 2, 3, 4, 5, 6].map((n) => ({ tag: `h${n}`, getAttrs: (dom) => ({ level: Number(dom.dataset.level) || Math.min(3, n) }) })),
      toDOM: (node) => [headingTag(node.attrs.level), { 'data-level': node.attrs.level }, 0],
    },
    quote: { group: 'block', content: 'block+', defining: true, parseDOM: [{ tag: 'blockquote' }], toDOM: () => ['blockquote', 0] },
    bullet_list: { group: 'block', content: 'list_item+', parseDOM: [{ tag: 'ul' }], toDOM: () => ['ul', 0] },
    ordered_list: {
      group: 'block', content: 'list_item+', attrs: { start: { default: 1 } },
      parseDOM: [{ tag: 'ol', getAttrs: (dom) => ({ start: dom.start || 1 }) }],
      toDOM: (node) => ['ol', node.attrs.start > 1 ? { start: node.attrs.start } : {}, 0],
    },
    list_item: { content: 'block+', defining: true, parseDOM: [{ tag: 'li' }], toDOM: () => ['li', 0] },
    code_block: {
      group: 'block', content: 'text*', marks: '', code: true, defining: true, attrs: { language: { default: null } },
      parseDOM: [{ tag: 'pre', preserveWhitespace: 'full', getAttrs: (dom) => ({ language: dom.dataset.language ?? /language-([\w+#.-]+)/.exec(dom.querySelector('code')?.className)?.[1] ?? null }) }],
      toDOM: (node) => ['pre', node.attrs.language ? { 'data-language': node.attrs.language } : {}, ['code', 0]],
    },
    divider: { group: 'block', parseDOM: [{ tag: 'hr' }], toDOM: () => ['hr'] },
    // An immutable file or an uploaded file whose token will be claimed on save.
    image: unit('image', { file: null, caption: '' }),
    video: unit('video', { file: null, posterId: null, title: '' }),
    audio: unit('audio', { file: null, title: '' }),
    file: unit('file', { file: null, title: '' }),
    // neither postId nor href: a card that is still to be pointed somewhere. For a post the rest is only for showing it.
    link_card: unit('link_card', { postId: null, href: null, title: '', description: '', image: null, imageId: null, missing: false, source: null, original: null }),
    text: { group: 'inline' },
    hard_break: { group: 'inline', inline: true, selectable: false, linebreakReplacement: true, parseDOM: [{ tag: 'br' }], toDOM: () => ['br'] },
  },
  marks: {
    link: {
      attrs: { href: { default: null }, postId: { default: null }, source: { default: null } }, inclusive: false,
      parseDOM: [{ tag: 'a[href]', getAttrs: (dom) => linkTarget(dom.getAttribute('href')) ?? false }],
      toDOM: ({ attrs }) => ['a', { href: addressOf(attrs), class: attrs.postId ? s.inLink : s.exLink }, 0],
    },
    // only sizes set here: pasted pages carry a size on everything
    size: {
      attrs: { px: {} },
      parseDOM: [{ tag: 'span[data-size]', getAttrs: (dom) => ({ px: Number(dom.dataset.size) }) }],
      toDOM: ({ attrs }) => ['span', { 'data-size': attrs.px, style: `font-size: ${attrs.px}px` }, 0],
    },
    bold: mark('strong', [
      { tag: 'b', getAttrs: (dom) => dom.style.fontWeight !== 'normal' && null },
      { style: 'font-weight', getAttrs: (v) => /^(bold(er)?|[6-9]\d\d)$/.test(v) && null },
    ]),
    italic: mark('em', [{ tag: 'i' }, { style: 'font-style=italic' }]),
    underline: mark('u', [{ style: 'text-decoration', consuming: false, getAttrs: (v) => v.includes('underline') && null }]),
    strike: mark('s', [{ tag: 'del' }, { tag: 'strike' }, { style: 'text-decoration', consuming: false, getAttrs: (v) => v.includes('line-through') && null }]),
    code: mark('code', [], { code: true }),
  },
});
