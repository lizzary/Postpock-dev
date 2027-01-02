/** A length from the style sheets in px: what something with that style measures. */
function measure(style, side) {
  const probe = Object.assign(document.createElement('i'), { style: `position:absolute;visibility:hidden;${style}` });
  document.body.append(probe);
  const px = probe[side];
  probe.remove();
  return px;
}
/** px that are covered at the top of the window while a page is scrolled: --stick, where its own bars come to rest. */
export const stickTop = () => measure('height:var(--stick)', 'offsetHeight');
/** How wide a page is without its margins: what hangs there has its right size from the start, before there is anything to be measured. */
export const pageWidth = () => measure('width:min(var(--maxw), 100% - 2 * var(--gutter))', 'clientWidth');
