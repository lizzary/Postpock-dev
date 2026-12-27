// What can be done to the text, as ProseMirror commands: (state, dispatch) → was it possible? Without `dispatch` they
// only answer that. describe() is the other direction: what the caret or selection is in, for the toolbar.
import { setBlockType, toggleMark } from 'prosemirror-commands';
import { redoDepth, undoDepth } from 'prosemirror-history';
import { NodeRange } from 'prosemirror-model';
import { liftListItem, sinkListItem, wrapRangeInList } from 'prosemirror-schema-list';
import { NodeSelection, Selection, TextSelection } from 'prosemirror-state';
import { findWrapping, liftTarget } from 'prosemirror-transform';
import { schema } from './schema.js';

const { nodes, marks } = schema;
const isUnit = (node) => node.type.spec.group === 'unit';
const isList = (node) => node.type === nodes.bullet_list || node.type === nodes.ordered_list;

/** The innermost block around the whole selection that `test` accepts: { node, pos }. */
function around({ $from, to }, test) {
  for (let d = $from.depth; d > 0; d--) if (test($from.node(d)) && $from.end(d) >= to) return { node: $from.node(d), pos: $from.before(d) };
  return null;
}

/** Commands run one after another, each on the result of the one before, as a single step for undo. */
const inOneStep = (...commands) => (state, dispatch) => {
  const tr = state.tr;
  for (const command of commands) {
    let part = null;
    if (!command(state, (t) => { part = t; })) return false;
    part.steps.forEach((step) => tr.step(step));
    state = state.apply(part);
  }
  dispatch?.(tr.setSelection(Selection.fromJSON(tr.doc, state.selection.toJSON())).scrollIntoView());
  return true;
};

const isBlank = (node) => node?.type === nodes.paragraph && !node.content.size;

/** The blocks the selection covers, without the empty last line of the text that "select all" takes along. */
function blocksIn({ doc, selection: { $from, $to } }) {
  const range = $from.blockRange($to);
  const spare = range?.depth === 0 && range.endIndex === doc.childCount && range.endIndex - range.startIndex > 1 && isBlank(doc.lastChild);
  return spare ? new NodeRange(doc.resolve(range.start), doc.resolve(range.end - 2), 0) : range;
}
const nodesOf = (range) => range.parent.children.slice(range.startIndex, range.endIndex);

/** Go on writing at `pos`, between two blocks: on the empty line that is there already, or on a new one. */
export function goOnAt(tr, pos) {
  if (!isBlank(tr.doc.resolve(pos).nodeAfter)) tr.insert(pos, nodes.paragraph.create());
  return tr.setSelection(TextSelection.create(tr.doc, pos + 1)).scrollIntoView();
}

// ------------------------------------------------------------------ text style
export const toggle = (name) => toggleMark(marks[name]);
/** As a question: is there text in the selection that takes formatting? (Not in code, nor in a picture.) */
const canFormat = toggleMark(marks.bold);
export const setText = setBlockType(nodes.paragraph);
export const setHeading = (level) => setBlockType(nodes.heading, { level });

/** px: a font size, or null for the default. */
export const setSize = (px) => (state, dispatch) => {
  const { empty, ranges } = state.selection;
  if (!canFormat(state)) return false;
  const tr = state.tr, mark = px && marks.size.create({ px });
  if (empty) { if (mark) tr.addStoredMark(mark); else tr.removeStoredMark(marks.size); }
  for (const r of ranges) { if (mark) tr.addMark(r.$from.pos, r.$to.pos, mark); else tr.removeMark(r.$from.pos, r.$to.pos, marks.size); }
  dispatch?.(tr);
  return true;
};

/** Back to plain text; links stay links. */
export const clearFormat = (state, dispatch) => {
  const { empty, from, to } = state.selection;
  if (empty) return false;
  const tr = state.tr;
  for (const type of Object.values(marks)) if (type !== marks.link) tr.removeMark(from, to, type);
  dispatch?.(tr);
  return true;
};

// ------------------------------------------------------------------ blocks
/** Every paragraph or heading becomes an item; a selection with anything else in it cannot be made a list. */
const toggleList = (type) => (state, dispatch) => {
  const list = around(state.selection, isList);
  if (list?.node.type === type) return liftListItem(nodes.list_item)(state, dispatch);
  if (list) { dispatch?.(state.tr.setNodeMarkup(list.pos, type)); return true; }
  const range = blocksIn(state);
  if (!range || !nodesOf(range).every((node) => node.type === nodes.paragraph || node.type === nodes.heading)) return false;
  const tr = state.tr.setBlockType(range.start, range.end, nodes.paragraph);
  if (!wrapRangeInList(tr, new NodeRange(tr.doc.resolve(range.start), tr.doc.resolve(range.end), range.depth), type)) return false;
  dispatch?.(tr.scrollIntoView());
  return true;
};
export const toggleBulletList = toggleList(nodes.bullet_list);
export const toggleOrderedList = toggleList(nodes.ordered_list);
/** An item goes one level deeper, or one up and at last out of the list. */
export const indent = sinkListItem(nodes.list_item), outdent = liftListItem(nodes.list_item);

export const toggleQuote = (state, dispatch) => {
  const { $from, $to } = state.selection;
  const quoted = $from.blockRange($to, (node) => node.type === nodes.quote), out = quoted && liftTarget(quoted);
  const range = out == null && blocksIn(state), wrapping = range && findWrapping(range, nodes.quote);
  if (out == null && !wrapping) return false;
  dispatch?.((wrapping ? state.tr.wrap(range, wrapping) : state.tr.lift(quoted, out)).scrollIntoView());
  return true;
};

/** Several blocks become one code block, line by line. */
export const toggleCodeBlock = (state, dispatch) => {
  if (state.selection.$from.parent.type === nodes.code_block) return setText(state, dispatch);
  const range = blocksIn(state);
  if (!range?.parent.canReplaceWith(range.startIndex, range.endIndex, nodes.code_block) || nodesOf(range).some(isUnit)) return false;
  const text = state.doc.textBetween(range.start, range.end, '\n', '\n');
  const tr = state.tr.replaceWith(range.start, range.end, nodes.code_block.create(null, text ? schema.text(text) : null));
  dispatch?.(tr.setSelection(TextSelection.create(tr.doc, range.start + 1 + text.length)).scrollIntoView());
  return true;
};

/** Swap a block of the body with the one above (−1) or below (1): the one the caret is in, or the one at `at`. */
export const moveBlock = (dir, at) => (state, dispatch) => {
  const { doc, selection } = state;
  const $at = doc.resolve(at ?? selection.from), index = $at.index(0), other = doc.maybeChild(index + dir);
  // the empty line at the end is only there to write on
  if (!other || (dir > 0 && index + dir === doc.childCount - 1 && isBlank(other))) return false;
  const pos = $at.posAtIndex(index, 0), node = doc.child(index);
  const to = dir < 0 ? pos - other.nodeSize : pos + other.nodeSize;
  const tr = state.tr.delete(pos, pos + node.nodeSize).insert(to, node);
  const inside = (p) => p > pos && p < pos + node.nodeSize;
  if (isUnit(node)) tr.setSelection(NodeSelection.create(tr.doc, to));
  else if (inside(selection.anchor) && inside(selection.head)) tr.setSelection(TextSelection.create(tr.doc, selection.anchor - pos + to, selection.head - pos + to));
  dispatch?.(tr.scrollIntoView());
  return true;
};

/**
 * Put blocks on lines of their own, at the caret or at `at`, and go on writing after them (where no text follows, the
 * last of them is selected instead: no empty line is left behind). An empty line gives way to them, a paragraph is
 * split where the caret is, and inside a list or quote they come after the whole of it.
 */
export const insertBlocks = (blocks, at) => (state, dispatch) => {
  const tr = state.tr;
  const $pos = at == null ? state.selection.$to : state.doc.resolve(at);
  let start = $pos.pos, end = $pos.pos;
  if ($pos.depth > 0) {
    const top = $pos.node(1), offset = $pos.depth === 1 && !top.type.spec.code ? $pos.parentOffset : top.content.size;
    if (isBlank(top)) [start, end] = [$pos.before(1), $pos.after(1)];
    else if (offset === 0) start = end = $pos.before(1);
    else if (offset === top.content.size) start = end = $pos.after(1);
    else { tr.split($pos.pos); start = end = $pos.pos + 1; }
  }
  tr.replaceWith(start, end, blocks);
  const after = start + blocks.reduce((n, b) => n + b.nodeSize, 0), next = tr.doc.resolve(after).nodeAfter;
  if (!next) tr.insert(after, nodes.paragraph.create());
  tr.setSelection(!next || next.isTextblock ? TextSelection.create(tr.doc, after + 1) : NodeSelection.create(tr.doc, after - blocks.at(-1).nodeSize));
  dispatch?.(tr.scrollIntoView());
  return true;
};

// ------------------------------------------------------------------ links
/** The link around the caret or selection: { from, to, target: { href, postId } }. */
export function linkAt({ selection: { $from, to } }) {
  const { parent, parentOffset } = $from, start = $from.pos - parentOffset;
  let run = null, found = null;
  parent.forEach((child, offset) => {
    const mark = marks.link.isInSet(child.marks);
    if (mark && run?.mark.eq(mark)) run.to = offset + child.nodeSize;
    else run = mark && { mark, from: offset, to: offset + child.nodeSize };
    if (run && run.from <= parentOffset && parentOffset <= run.to) found = run;
  });
  return found && start + found.to >= to ? { from: start + found.from, to: start + found.to, target: found.mark.attrs } : null;
}

export const canLink = ({ selection: { $from } }) => $from.parent.inlineContent && $from.parent.type.allowsMarkType(marks.link);

/** Point the selection (or the link the caret is in) somewhere; with nothing selected, `text` is put in as the link. */
export const setLink = (target, text) => (state, dispatch) => {
  const { from, to } = linkAt(state) ?? state.selection;
  if (!canLink(state)) return false;
  const tr = state.tr, mark = marks.link.create(target);
  if (from === to) tr.insert(from, schema.text(text, mark.addToSet(state.storedMarks ?? state.selection.$from.marks())));
  else tr.addMark(from, to, mark);
  dispatch?.(tr.removeStoredMark(marks.link).scrollIntoView());
  return true;
};

export const removeLink = (state, dispatch) => {
  const link = linkAt(state);
  if (link) dispatch?.(state.tr.removeMark(link.from, link.to, marks.link));
  return !!link;
};

/** Show the link the caret is in as a card, on a line of its own where the link was. */
export const linkToCard = (attrs) => inOneStep(
  (state, dispatch) => { const link = linkAt(state); if (link) dispatch?.(state.tr.delete(link.from, link.to)); return !!link; },
  insertBlocks([nodes.link_card.create(attrs)]),
);

// ------------------------------------------------------------------ what the selection is in
export function describe(state) {
  const { selection, doc } = state;
  const { $from, from, to, empty } = selection, block = $from.parent;
  const here = state.storedMarks ?? $from.marks();
  const has = (type) => (empty ? !!type.isInSet(here) : doc.rangeHasMark(from, to, type));
  const sizes = new Set();
  if (empty) sizes.add(marks.size.isInSet(here)?.attrs.px ?? null);
  else doc.nodesBetween(from, to, (node) => { if (node.isText) sizes.add(marks.size.isInSet(node.marks)?.attrs.px ?? null); });
  const list = around(selection, isList);
  const headings = [];
  doc.forEach((node, pos) => { if (node.type === nodes.heading && node.content.size) headings.push({ pos, level: node.attrs.level, text: node.textContent }); });
  return {
    style: block.type === nodes.heading ? `h${block.attrs.level}` : block.type === nodes.paragraph ? 'text' : null,
    /** px, null for the default, undefined when the selection mixes sizes */
    size: sizes.size > 1 ? undefined : [...sizes][0] ?? null,
    active: {
      ...Object.fromEntries(['bold', 'italic', 'underline', 'strike', 'code'].map((name) => [name, has(marks[name])])),
      link: !!linkAt(state), bulletList: list?.node.type === nodes.bullet_list, orderedList: list?.node.type === nodes.ordered_list,
      quote: !!around(selection, (node) => node.type === nodes.quote), codeBlock: block.type === nodes.code_block,
    },
    can: {
      format: canFormat(state), link: canLink(state), bulletList: toggleBulletList(state), orderedList: toggleOrderedList(state),
      indent: indent(state), quote: toggleQuote(state), codeBlock: toggleCodeBlock(state), undo: undoDepth(state) > 0, redo: redoDepth(state) > 0,
    },
    /** where the caret waits on an empty line of the body, if it does */
    emptyLine: empty && $from.depth === 1 && isBlank(block) ? $from.before(1) : null,
    headings,
  };
}
