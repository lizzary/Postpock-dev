/** px that are covered at the top of the window while a page is scrolled: --stick, where its own bars come to rest. */
export const stickTop = () => {
  const probe = Object.assign(document.createElement('i'), { style: 'position:absolute;visibility:hidden;height:var(--stick)' });
  document.body.append(probe);
  const { offsetHeight } = probe;
  probe.remove();
  return offsetHeight;
};
