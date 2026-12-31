// Pictures, video and audio: which files count, and the notes people make on them. Notes belong to their file, and are
// indexed with it: what is written in them as text, and in a video the frames they were made at as pictures.
//
//   on a picture      { id, text, x, y, marks: [{ pen, width, points: [x, y, x, y, …] }] }
//                     what was drawn, and the text box beside it. Places are shares of the picture's width and height,
//                     widths of its width. A box may stand next to the picture and a mark may cross its border: there
//                     they are below 0 or above 1.
//   in video, audio   { id, at (seconds), title, text, frame (address of the picture of that moment, once it is indexed) }
export const PENS = { yellow: '#ffd766', red: '#ff7d6b', blue: '#74cdf4', white: '#fffaf0' };

// Immediate editor limits. The service validates the submitted notes.
export const NOTE_LIMITS = { boxes: 20, box: 200, title: 60, text: 1000 };
