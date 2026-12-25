const isMac = /Mac|iPhone|iPad/.test(navigator.platform);
/** The name of a shortcut as it is written on this computer: shortcut('K') → "Ctrl K" or "Cmd K". */
export const shortcut = (keys) => `${isMac ? 'Cmd' : 'Ctrl'} ${keys}`;
