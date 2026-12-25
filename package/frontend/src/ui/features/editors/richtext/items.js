// What can be put into a post. The toolbar and the "/" menu offer the same things.
import { insertBlocks, setHeading, setText, toggleBulletList, toggleCodeBlock, toggleOrderedList, toggleQuote } from './commands.js';
import { schema } from './schema.js';

const { divider, link_card: linkCard } = schema.nodes;

/** command: what it does to the text · file: the kind of file to ask for · words: what finds it besides its name */
const TEXT_ITEMS = [
  { id: 'text', icon: 'text', command: setText, words: 'paragraph' },
  { id: 'heading1', icon: 'heading-1', command: setHeading(1), words: 'h1 title' },
  { id: 'heading2', icon: 'heading-2', command: setHeading(2), words: 'h2' },
  { id: 'heading3', icon: 'heading-3', command: setHeading(3), words: 'h3' },
];
export const BLOCK_ITEMS = [
  { id: 'bulletList', icon: 'list', command: toggleBulletList, words: 'ul unordered', keys: 'Shift 8' },
  { id: 'orderedList', icon: 'list-ordered', command: toggleOrderedList, words: 'ol 123', keys: 'Shift 7' },
  { id: 'quote', icon: 'quote', command: toggleQuote, words: 'blockquote', keys: 'Shift 9' },
  { id: 'codeBlock', icon: 'code-block', command: toggleCodeBlock, words: 'pre' },
  { id: 'divider', icon: 'divider', command: insertBlocks([divider.create()]), words: 'hr line' },
];
export const INSERT_ITEMS = [
  { id: 'image', icon: 'image', file: 'image', words: 'picture photo' },
  { id: 'video', icon: 'video', file: 'video', words: 'film movie' },
  { id: 'audio', icon: 'audio', file: 'audio', words: 'music sound' },
  { id: 'file', icon: 'file', file: 'file', words: 'attachment zip' },
  { id: 'linkCard', icon: 'link-card', command: insertBlocks([linkCard.create()]), words: 'card post url' },
];
export const MENU_ITEMS = [...TEXT_ITEMS, ...BLOCK_ITEMS, ...INSERT_ITEMS];
