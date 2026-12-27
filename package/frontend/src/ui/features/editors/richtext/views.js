// How ProseMirror shows the blocks it does not draw itself.
import { Selection } from 'prosemirror-state';
import content from '../../../components/content.module.css';
import { isWide } from '../../../components/content.jsx';
import s from './RichEditor.module.css';

const CONTROLS = 'input, textarea, button, [role="slider"], [data-own]';
let seq = 0;

/** The place of a picture, player, file or card in the text. React fills it in through a portal (see units.jsx). */
export class UnitView {
  key = `unit-${++seq}`;
  selected = false;
  /** Was it put in just now, rather than being there when the editor opened? */
  isNew;

  constructor(node, getPos, session) {
    this.getPos = getPos;
    this.session = session;
    this.isNew = session.settled;
    this.dom = document.createElement('div');
    this.#show(node);
    // the block can be dragged, but not by the controls in it: a scrubber or a text field has its own use for that
    let onControl = false;
    this.dom.addEventListener('pointerdown', (e) => { onControl = !!e.target.closest(CONTROLS) && !e.target.closest('[data-grip]'); }, true);
    this.dom.addEventListener('dragstart', (e) => { if (onControl) { e.preventDefault(); e.stopPropagation(); } });
    session.units.push(this);
  }
  #show(node) {
    this.node = node;
    const { file } = node.attrs, wide = node.type.name === 'video' || (node.type.name === 'image' && isWide(file));
    this.dom.className = `${s.unit} ${wide ? s.unitWide : ''} ${this.selected ? s.unitSelected : ''}`;
  }

  // ---------------------------------------------------------------- what the block can do
  set(attrs) {
    const { view } = this.session, pos = this.getPos();
    if (!view || pos === undefined) return;            // gone while a file was being chosen
    const { tr } = view.state;
    for (const [name, value] of Object.entries(attrs)) tr.setNodeAttribute(pos, name, value);
    view.dispatch(tr);
  }
  remove() {
    const { view } = this.session, pos = this.getPos();
    view.dispatch(view.state.tr.delete(pos, pos + this.node.nodeSize));
    this.session.back();
  }

  /** Go on writing under the block. */
  leave() {
    const { view } = this.session, { doc, tr } = view.state;
    view.dispatch(tr.setSelection(Selection.near(doc.resolve(this.getPos() + this.node.nodeSize))).scrollIntoView());
    view.focus();
  }

  // ---------------------------------------------------------------- called by ProseMirror
  update(node) { if (node.type !== this.node.type) return false; this.#show(node); return true; }
  selectNode() { this.selected = true; this.#show(this.node); }
  deselectNode() { this.selected = false; this.#show(this.node); }
  stopEvent(e) { return !e.type.startsWith('drag') && e.type !== 'drop' && !!e.target.closest?.(CONTROLS) && !e.target.closest('[data-grip]'); }
  ignoreMutation() { return true; }
  destroy() { this.session.units = this.session.units.filter((u) => u !== this); }
}

/** A code block with a small field for its language in the corner. */
export class CodeView {
  constructor(node, view, getPos, label) {
    this.node = node;
    this.dom = Object.assign(document.createElement('div'), { className: content.codeBlock });
    const pre = this.dom.appendChild(document.createElement('pre'));
    this.contentDOM = pre.appendChild(document.createElement('code'));
    this.field = Object.assign(document.createElement('input'), { className: s.language, placeholder: label, value: node.attrs.language ?? '', spellcheck: false, maxLength: 24 });
    this.field.setAttribute('aria-label', label);
    this.field.addEventListener('input', () => view.dispatch(view.state.tr.setNodeAttribute(getPos(), 'language', this.field.value.trim() || null)));
    this.field.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); view.focus(); } });
    this.dom.appendChild(this.field);
  }
  update(node) {
    if (node.type !== this.node.type) return false;
    this.node = node;
    if (document.activeElement !== this.field) this.field.value = node.attrs.language ?? '';
    return true;
  }
  stopEvent(e) { return e.target === this.field; }
  ignoreMutation(m) { return !this.contentDOM.contains(m.target); }
}
