// Pictures, video and audio: which files count, and the notes people make on them. What is written in the notes belongs
// to the text of the post, and to its text index.
//
//   on a picture      { id, text, x, y, marks: [{ pen, width, points: [x, y, x, y, …] }] }
//                     what was drawn, and the text box beside it. Places are shares of the picture's width and height
//                     (a box may stand next to the picture, so its own can be below 0 or above 1), widths of its width.
//   in video, audio   { id, at (seconds), title, text }
export const PENS = { yellow: '#ffd766', red: '#ff7d6b', blue: '#74cdf4', white: '#fffaf0' };

// Immediate editor limits. The service validates the submitted notes.
export const NOTE_LIMITS = { boxes: 20, box: 200, title: 60, text: 1000 };
