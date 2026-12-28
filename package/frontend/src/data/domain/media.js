// Pictures, video and audio: which files count, and the notes people make on them. What is written in the notes belongs
// to the text of the post, and to its text index.
//
//   on a picture      { id, text, x, y, marks: [{ pen, width, points: [x, y, x, y, …] }] }
//                     what was drawn, and the text box beside it. Places are shares of the picture's width and height
//                     (a box may stand next to the picture, so its own can be below 0 or above 1), widths of its width.
//   in video, audio   { id, at (seconds), title, text }
import { kindOfExt } from './fileKinds.js';

export const MEDIA_KINDS = ['image', 'video', 'audio'];
export const PENS = { yellow: '#ffd766', red: '#ff7d6b', blue: '#74cdf4', white: '#fffaf0' };
/** 'image' | 'video' | 'audio', or null for any other file. */
export const mediaKindOf = (ext) => { const kind = kindOfExt(ext); return MEDIA_KINDS.includes(kind) ? kind : null; };
/** The same for a file of a post. Its cover only dresses the post and is none of its media. */
export const mediaKindOfFile = (file) => (file.resource === 'cover' ? null : mediaKindOf(file.ext));

/** At most so many text boxes on a picture, so many letters in each; and the same for a moment of a video or a recording. */
export const NOTE_LIMITS = { boxes: 20, box: 200, title: 60, text: 1000 };

/** What a note says, as one text to search in. */
export const wordsOf = (note) => [note.title, note.text].filter(Boolean).join('\n');
/** Everything that is written on a file, note by note: marks alone say nothing. */
export const writtenOn = (file) => (file.notes ?? []).map(wordsOf).filter(Boolean);

/** Notes as they are kept: within their limits, in order, and without those that hold nothing at all. */
export function tidyNotes(kind, notes) {
  const cut = (text, most) => String(text ?? '').trim().slice(0, most);
  if (kind === 'image') {
    return notes.map((n) => ({ id: n.id, text: cut(n.text, NOTE_LIMITS.box), x: n.x, y: n.y, marks: n.marks ?? [] }))
      .filter((n) => n.text || n.marks.length).slice(0, NOTE_LIMITS.boxes);
  }
  return notes.map((n) => ({ id: n.id, at: Math.max(0, n.at), title: cut(n.title, NOTE_LIMITS.title), text: cut(n.text, NOTE_LIMITS.text) }))
    .filter((n) => n.title || n.text).sort((a, b) => a.at - b.at);
}
