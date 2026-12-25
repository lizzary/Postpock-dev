// Formatting while typing: Markdown that turns into what it means, and the keyboard shortcuts.
import { baseKeymap, chainCommands, newlineInCode, toggleMark } from 'prosemirror-commands';
import { redo, undo } from 'prosemirror-history';
import { InputRule, inputRules, textblockTypeInputRule, undoInputRule, wrappingInputRule } from 'prosemirror-inputrules';
import { keymap } from 'prosemirror-keymap';
import { liftListItem, sinkListItem, splitListItem } from 'prosemirror-schema-list';
import { linkTarget } from '../../../lib/address.js';
import { goOnAt, moveBlock, setHeading, setText, toggleBulletList, toggleOrderedList, toggleQuote } from './commands.js';
import { schema } from './schema.js';

const { nodes, marks } = schema;

// ------------------------------------------------------------------ Markdown
// Markers may follow a CJK character directly (这是**重点**), which has no spaces to go by, but not a Latin one (2*3*4).
// Chinese keyboards type “》” for ">", “·” for "`" and “、” after a number, so those work as well.

/** `text` between markers becomes `text` with a mark. The last marker is the character being typed. */
const markRule = (type, re) => new InputRule(re, (state, [all, text], start, end) => {
  const open = all.indexOf(text);
  return state.tr.delete(start + open + text.length, end).delete(start, start + open)
    .addMark(start, start + text.length, type.create()).removeStoredMark(type);
}, { inCodeMark: false });

const FENCE = String.raw`^(?:\x60{3}|·{3})([\w+#.-]*)`;
const CJK = String.raw`\u3000-\u9fff\uff00-\uffef`;
/** An address at the start, after a space or right after CJK text. A space or CJK text also ends it. */
const ADDRESS = String.raw`(?:^|[\s${CJK}])(https?://[^\s${CJK}]+)`;

const rules = [
  textblockTypeInputRule(/^(#{1,6})\s$/, nodes.heading, (m) => ({ level: Math.min(3, m[1].length) })),
  textblockTypeInputRule(new RegExp(String.raw`${FENCE}\s$`), nodes.code_block, (m) => ({ language: m[1] || null })),
  wrappingInputRule(/^\s*[-+*]\s$/, nodes.bullet_list),
  wrappingInputRule(/^(\d{1,3})[.)、]\s$/, nodes.ordered_list, (m) => ({ start: Number(m[1]) }), (m, node) => node.childCount + node.attrs.start === Number(m[1])),
  wrappingInputRule(/^\s*[>》]\s$/, nodes.quote),
  // --- on a line of its own
  new InputRule(/^(?:---|\*\*\*|___)$/, (state, _match, start) => {
    const $start = state.doc.resolve(start), at = $start.index(-1);
    if (!$start.node(-1).canReplaceWith(at, at + 1, nodes.divider)) return null;
    return goOnAt(state.tr.replaceWith($start.before(), $start.after(), nodes.divider.create()), $start.before() + 1);
  }),
  markRule(marks.bold, /(?<!\*)\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/),
  markRule(marks.bold, /(?<![_\w])__([^_\s](?:[^_]*[^_\s])?)__$/),
  markRule(marks.italic, /(?<![*\w])\*([^*\s](?:[^*]*[^*\s])?)\*$/),
  markRule(marks.italic, /(?<![_\w])_([^_\s](?:[^_]*[^_\s])?)_$/),
  markRule(marks.strike, /(?<!~)~~([^~\s](?:[^~]*[^~\s])?)~~$/),
  markRule(marks.code, /(?<![`\w])`([^`]+)`$/),
  new InputRule(/(?<!!)\[([^[\]]+)\]\(([^()\s]+)\)$/, (state, [, text, address], start, end) => {
    const target = linkTarget(address);
    return target && state.tr.replaceWith(start, end, schema.text(text, [marks.link.create(target)]));
  }, { inCodeMark: false }),
  // an address becomes a link once something follows it (Enter does the same, below)
  new InputRule(new RegExp(String.raw`${ADDRESS}(?:\s|[${CJK}]+)$`), (state, [all, address], start, end, typed) => {
    const tr = linkAddress(state, start + all.indexOf(address), address);
    return tr && (typed ? tr.insertText(typed, end) : tr);
  }, { inCodeMark: false }),
];
export const markdownTyping = () => inputRules({ rules });

/** Make a link of the address written at `from` (the punctuation after it is not part of it), unless it is one already. */
function linkAddress(state, from, written) {
  const address = written.replace(/[.,;:!?)\]]+$/, ''), target = linkTarget(address), to = from + address.length;
  if (!target || !state.doc.resolve(from).parent.type.allowsMarkType(marks.link) || state.doc.rangeHasMark(from, to, marks.link)) return null;
  return state.tr.addMark(from, to, marks.link.create(target)).removeStoredMark(marks.link);
}

// ------------------------------------------------------------------ keys
const inCode = (state) => state.selection.$from.parent.type === nodes.code_block;

/** Enter after ``` starts a code block. */
const openFence = (state, dispatch) => {
  const { $from, empty } = state.selection;
  const m = empty && $from.parent.type === nodes.paragraph && $from.parentOffset === $from.parent.content.size && new RegExp(`${FENCE}$`).exec($from.parent.textContent);
  if (!m || !$from.node(-1).canReplaceWith($from.index(-1), $from.indexAfter(-1), nodes.code_block)) return false;
  const tr = state.tr.delete($from.start(), $from.end());
  dispatch?.(tr.setBlockType($from.start(), $from.start(), nodes.code_block, { language: m[1] || null }).scrollIntoView());
  return true;
};

/** A third Enter at the end of a code block leaves it. */
const leaveCode = (state, dispatch) => {
  const { $from, empty } = state.selection;
  if (!empty || !inCode(state) || $from.parentOffset < $from.parent.content.size || !$from.parent.textContent.endsWith('\n\n')) return false;
  dispatch?.(goOnAt(state.tr.delete($from.pos - 2, $from.pos), $from.after() - 2));
  return true;
};

const enter = chainCommands(openFence, leaveCode, splitListItem(nodes.list_item), baseKeymap.Enter);

const INDENT = '  ';
const indentCode = (state, dispatch) => { if (inCode(state)) dispatch?.(state.tr.insertText(INDENT)); return inCode(state); };
const outdentCode = (state, dispatch) => {
  if (!inCode(state)) return false;
  const { $from } = state.selection;
  const line = $from.start() + $from.parent.textContent.lastIndexOf('\n', $from.parentOffset - 1) + 1;
  const spaces = /^ {0,2}/.exec(state.doc.textBetween(line, $from.end()))[0].length;
  if (spaces) dispatch?.(state.tr.delete(line, line + spaces));
  return true;
};
/** In a list Tab never leaves the editor, even where an item cannot go any deeper. */
const stayInList = (state) => state.selection.$from.node(-1)?.type === nodes.list_item;

/** Backspace at the start of a heading or code block makes it plain text again. */
const resetBlock = (state, dispatch) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parentOffset > 0 || $from.parent.type === nodes.paragraph || !$from.parent.isTextblock) return false;
  return setText(state, dispatch);
};

const lineBreak = chainCommands(newlineInCode, (state, dispatch) => {
  if (!state.selection.$from.parent.inlineContent) return false;
  dispatch?.(state.tr.replaceSelectionWith(nodes.hard_break.create()).scrollIntoView());
  return true;
});

/** openLink: opens the link window (it needs the page, not only the document). */
export const shortcuts = ({ openLink }) => [
  keymap({
    'Mod-b': toggleMark(marks.bold), 'Mod-i': toggleMark(marks.italic), 'Mod-u': toggleMark(marks.underline),
    'Mod-Shift-x': toggleMark(marks.strike), 'Mod-e': toggleMark(marks.code), 'Mod-k': openLink,
    'Mod-Alt-0': setText, 'Mod-Alt-1': setHeading(1), 'Mod-Alt-2': setHeading(2), 'Mod-Alt-3': setHeading(3),
    'Mod-Shift-7': toggleOrderedList, 'Mod-Shift-8': toggleBulletList, 'Mod-Shift-9': toggleQuote,
    'Mod-z': undo, 'Mod-y': redo, 'Mod-Shift-z': redo,
    'Alt-ArrowUp': moveBlock(-1), 'Alt-ArrowDown': moveBlock(1),
    Enter: (state, dispatch, view) => {
      const { $from, empty } = state.selection;
      const address = empty && new RegExp(`${ADDRESS}$`).exec($from.parent.textBetween(0, $from.parentOffset, null, '\ufffc'))?.[1];
      const linked = address && linkAddress(state, $from.pos - address.length, address);
      if (!linked || !view) return enter(state, dispatch, view);
      view.dispatch(linked);
      return enter(view.state, view.dispatch, view);
    },
    'Shift-Enter': lineBreak,
    Tab: chainCommands(sinkListItem(nodes.list_item), indentCode, stayInList),
    'Shift-Tab': chainCommands(liftListItem(nodes.list_item), outdentCode),
    Backspace: chainCommands(undoInputRule, resetBlock, baseKeymap.Backspace),
  }),
  keymap(baseKeymap),
];
