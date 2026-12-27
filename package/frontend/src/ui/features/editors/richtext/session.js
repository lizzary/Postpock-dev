// One editor on the page: the ProseMirror view, and a snapshot of it for React.
import { dropCursor } from 'prosemirror-dropcursor';
import { gapCursor } from 'prosemirror-gapcursor';
import { history } from 'prosemirror-history';
import { Fragment, Slice } from 'prosemirror-model';
import { EditorState, Plugin, PluginKey, Selection } from 'prosemirror-state';
import { dropPoint } from 'prosemirror-transform';
import { Decoration, DecorationSet, EditorView } from 'prosemirror-view';
import 'prosemirror-view/style/prosemirror.css';
import 'prosemirror-gapcursor/style/gapcursor.css';
import { linkTarget } from '../../../lib/address.js';
import { isNarrow, isTouch } from '../../../lib/useNarrow.js';
import content from '../../../components/content.module.css';
import { describe } from './commands.js';
import { markdownSlice, markdownText } from './markdown.js';
import { schema } from './schema.js';
import { markdownTyping, shortcuts } from './typing.js';
import { CodeView, UnitView } from './views.js';
import s from './RichEditor.module.css';

const { nodes } = schema;

// ------------------------------------------------------------------ plugins
/** The last line is always a paragraph, so there is somewhere to go on after a picture or a card. */
const lastLine = new Plugin({
  appendTransaction: (_trs, _old, { doc, tr }) => (doc.lastChild.type === nodes.paragraph ? null : tr.insert(doc.content.size, nodes.paragraph.create())),
});

/** Marks the lines that show a hint: the only line of an empty text, or the empty line the caret is on. */
const hints = new Plugin({
  props: {
    decorations({ doc, selection: { $from, empty } }) {
      const only = doc.childCount === 1 && doc.firstChild.type === nodes.paragraph && !doc.firstChild.content.size;
      const here = empty && $from.depth === 1 && $from.parent.type === nodes.paragraph && !$from.parent.content.size;
      if (!only && !here) return null;
      const at = only ? 0 : $from.before();
      return DecorationSet.create(doc, [Decoration.node(at, at + 2, { class: only ? s.hintEmpty : s.hintLine })]);
    },
  },
});

/** The selection stays visible while the focus is in the toolbar or the link window. */
const blurred = new PluginKey('blurred');
const keepSelection = new Plugin({
  key: blurred,
  state: { init: () => false, apply: (tr, was) => tr.getMeta(blurred) ?? was },
  props: {
    decorations: (state) => (blurred.getState(state) && state.selection.$from.parent.inlineContent
      ? DecorationSet.create(state.doc, [Decoration.inline(state.selection.from, state.selection.to, { class: s.kept })]) : null),
    handleDOMEvents: {
      focus: (view) => { view.dispatch(view.state.tr.setMeta(blurred, false)); },
      blur: (view) => { view.dispatch(view.state.tr.setMeta(blurred, true)); },
    },
  },
});

/**
 * "/" at the start of a line or after a space opens the insert menu, and what is typed after it narrows the menu.
 * state: { from, query } while it is open. On a Chinese keyboard the key gives “、”, taken for "/" on an empty line only.
 */
const menuKey = new PluginKey('insertMenu');
const insertMenu = (host) => new Plugin({
  key: menuKey,
  state: {
    init: () => null,
    apply(tr, open, old, { doc, selection: { $from, empty } }) {
      if (tr.getMeta(menuKey) === 'close' || !empty || !$from.parent.inlineContent || $from.parent.type.spec.code) return null;
      if (!open) {
        const before = $from.parent.textBetween(0, $from.parentOffset, null, '\ufffc');
        // typed just now, not left over after something was deleted
        const typed = doc.content.size > old.doc.content.size;
        return typed && /(^|\s)\/$|^、$/.test(before) ? { from: $from.pos - 1, query: '' } : null;
      }
      const from = tr.mapping.map(open.from);
      if (from < $from.start() || from >= $from.pos) return null;
      const typed = doc.textBetween(from, $from.pos);
      return /^[/、]\S{0,24}$/.test(typed) ? { from, query: typed.slice(1) } : null;
    },
  },
  props: { handleKeyDown: (view, e) => !!menuKey.getState(view.state) && host.onMenuKey(e) },
});

/** Text without any markup, to tell a copied picture from a copied page that has pictures in it. */
const hasText = (html) => !!new DOMParser().parseFromString(html, 'text/html').body.textContent.trim();

const clipboard = (host) => new Plugin({
  props: {
    clipboardTextSerializer: markdownText,
    handlePaste(view, e, _slice, asPlainText) {
      const data = e.clipboardData, text = data.getData('text/plain'), html = data.getData('text/html');
      const { selection, tr } = view.state;
      if (data.files.length && !hasText(html)) { host.addFiles([...data.files]); return true; }
      if (asPlainText || selection.$from.parent.type.spec.code) return false;
      // an address: the selected text leads there, or it stands for itself
      const target = /^(https?:\/\/|#\/post\/)\S+$/.test(text.trim()) && linkTarget(text);
      if (target && selection.$from.sameParent(selection.$to) && selection.$from.parent.inlineContent) {
        const link = schema.mark('link', target);
        view.dispatch((selection.empty ? tr.insert(selection.from, schema.text(text.trim(), [link])) : tr.addMark(selection.from, selection.to, link)).scrollIntoView());
        return true;
      }
      const slice = markdownSlice(text, html);
      if (slice) view.dispatch(tr.replaceSelection(slice).scrollIntoView());
      return !!slice;
    },
    handleDrop(view, e, _slice, moved) {
      if (moved || !e.dataTransfer?.files.length) return false;
      const pos = view.posAtCoords({ left: e.clientX, top: e.clientY })?.pos ?? view.state.doc.content.size;
      const unit = new Slice(Fragment.from(nodes.file.create()), 0, 0);
      host.addFiles([...e.dataTransfer.files], dropPoint(view.state.doc, pos, unit) ?? pos);
      return true;
    },
  },
});

// ------------------------------------------------------------------ the session
/**
 * host: what the editor needs from its surroundings, kept up to date by RichEditor —
 *   onDoc(doc) · openLink() · addFiles(files, at?) · onMenuKey(event) → handled? · languageLabel
 */
export class Session {
  view = null;
  settled = false;          // the text the editor opened with is on the page
  /** The units on the page, as node views that React fills in (see views.js). */
  units = [];
  #listeners = new Set();
  #ownSlash = false;

  constructor(doc, host) {
    this.host = host;
    this.state = EditorState.create({
      doc,
      plugins: [
        insertMenu(host), clipboard(host), markdownTyping(), ...shortcuts({ openLink: () => { host.openLink(); return true; } }),
        history(), dropCursor({ class: s.dropLine, color: false, width: 2 }), gapCursor(), lastLine, hints, keepSelection,
      ],
    });
    this.#publish();
  }

  mount(place, attributes) {
    const unit = (node, view, getPos) => new UnitView(node, getPos, this);
    // the bars at the top and bottom of the page cover part of it
    const margin = isNarrow() ? { top: 72, right: 0, bottom: 128, left: 0 } : { top: 150, right: 0, bottom: 110, left: 0 };
    this.view = new EditorView({ mount: place }, {
      state: this.state, attributes: { class: `${content.text} ${s.surface}`, role: 'textbox', 'aria-multiline': 'true', ...attributes },
      scrollMargin: margin, scrollThreshold: margin,
      nodeViews: { image: unit, video: unit, audio: unit, file: unit, link_card: unit, code_block: (node, view, getPos) => new CodeView(node, view, getPos, this.host.languageLabel) },
      dispatchTransaction: (tr) => {
        const before = this.view.state;
        this.view.updateState(before.apply(tr));
        if (this.view.state.doc !== before.doc) this.host.onDoc(this.view.state.doc);
        this.#publish();
      },
    });
    this.settled = true;
    window.visualViewport?.addEventListener('resize', this.#inView);
    this.#publish();
  }
  /** Lets go of the page but keeps the state, so that mounting again goes on where it was. */
  unmount() {
    window.visualViewport?.removeEventListener('resize', this.#inView);
    this.state = this.view.state;
    this.view.destroy();
    this.view = null;
    this.settled = false;
  }

  /** The on-screen keyboard has come up over the text: the line that is written on stays in view. */
  #inView = () => { if (isTouch() && this.view.hasFocus()) this.view.dispatch(this.view.state.tr.scrollIntoView()); };

  /** Run a command and return to the text. */
  run(command) {
    command(this.view.state, this.view.dispatch, this.view);
    this.back();
  }
  /** Return to the text. With a finger only where it has not been left: the keyboard comes up for somebody who wants to write. */
  back() { if (!isTouch() || this.view.hasFocus()) this.view.focus(); }
  /** Put the caret at the start of the text, or into the block with this index. */
  focusBlock(index = 0) {
    const { doc, tr } = this.view.state;
    const pos = doc.resolve(0).posAtIndex(Math.min(index, doc.childCount - 1), 0);
    this.view.dispatch(tr.setSelection(Selection.near(doc.resolve(pos))));
    this.view.focus();
  }
  /** Go to the heading at `pos`, bringing it up under the toolbar. */
  goTo(pos) {
    const { doc, tr } = this.view.state;
    this.view.dispatch(tr.setSelection(Selection.near(doc.resolve(pos + doc.nodeAt(pos).nodeSize - 1), -1)));
    this.back();
    this.view.nodeDOM(pos).scrollIntoView({ behavior: 'smooth', block: 'start' });
  }

  /** Open the insert menu without anyone having typed "/": the sign goes again if nothing is chosen. */
  openMenu() {
    this.run((state, dispatch) => dispatch(state.tr.insertText('/')));
    this.#ownSlash = true;
  }
  closeMenu({ erase = this.#ownSlash } = {}) {
    const menu = menuKey.getState(this.view.state);
    if (!menu) return;
    const tr = this.view.state.tr.setMeta(menuKey, 'close');
    this.view.dispatch(erase ? tr.delete(menu.from, this.view.state.selection.from) : tr);
  }

  // ---------------------------------------------------------------- for React (useSyncExternalStore)
  subscribe = (fn) => { this.#listeners.add(fn); return () => this.#listeners.delete(fn); };
  getSnapshot = () => this.snapshot;
  #publish() {
    const state = this.view?.state ?? this.state;
    this.snapshot = { ...describe(state), menu: menuKey.getState(state) ?? null, units: [...this.units] };
    if (!this.snapshot.menu) this.#ownSlash = false;
    for (const fn of this.#listeners) fn();
  }
}
