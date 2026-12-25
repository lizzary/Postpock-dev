import { useState } from 'react';
import { chooseFiles } from '../lib/files.js';
import s from './filedrop.module.css';

/** A place for one file: click to choose it, or drop it there. kind: what to ask for (see chooseFiles). */
export function FileDrop({ kind, label, onFile, className, children }) {
  const [over, setOver] = useState(false);
  const choose = async () => { const [file] = await chooseFiles(kind); if (file) onFile(file); };
  return (
    <button type="button" className={`${s.drop} ${className ?? ''}`} data-over={over} aria-label={label} onClick={choose}
      onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)}
      onDrop={(e) => { e.preventDefault(); e.stopPropagation(); setOver(false); const [file] = e.dataTransfer.files; if (file) onFile(file); }}>
      {children}
    </button>
  );
}
